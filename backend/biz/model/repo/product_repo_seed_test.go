package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// TestProductRepo_Seed 测试 Catalog 模块完整链路：
//   - 1 个 cloud_resource_type
//   - 2 个 product_categories（root + child）
//   - 3 个 products
//   - 3 个 spec_templates
//
// 用时间戳生成唯一 code 避免数据冲突，测试结束后硬删除。
func TestProductRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()

	ctx := context.Background()
	r := NewProductRepo()
	ts := time.Now().UnixNano()

	// ------- 1) cloud_resource_type -------
	crtCode := fmt.Sprintf("seed_crt_%d", ts)
	crt := &entity.CloudResourceType{
		Code:            crtCode,
		Name:            "Seed Compute",
		ProvisionerType: "seed",
		SortOrder:       0,
		Status:          1,
	}
	if !r.CreateCloudResourceType(ctx, crt) {
		t.Fatalf("create cloud_resource_type failed")
	}
	got := r.GetCloudResourceTypeByCode(ctx, crtCode)
	if got == nil {
		t.Fatalf("expected cloud_resource_type %s to be found", crtCode)
	}
	defer hardDeleteRow(ctx, t, "cloud_resource_types", "code = $1", crtCode)

	// ------- 2) product_categories: root + child -------
	rootCatCode := fmt.Sprintf("seed_cat_root_%d", ts)
	root := &entity.ProductCategory{
		ParentId:  zeronull.Int8(0),
		Name:      "Seed Root",
		Code:      rootCatCode,
		SortOrder: 0,
		Status:    1,
	}
	if !r.CreateProductCategory(ctx, root) {
		t.Fatalf("create root category failed")
	}
	defer hardDeleteRow(ctx, t, "product_categories", "code = $1", rootCatCode)
	rootEnt := r.GetCategoryByCode(ctx, rootCatCode)
	if rootEnt == nil {
		t.Fatalf("expected root category to be persisted")
	}

	childCatCode := fmt.Sprintf("seed_cat_child_%d", ts)
	child := &entity.ProductCategory{
		ParentId:  zeronull.Int8(rootEnt.Id),
		Name:      "Seed Child",
		Code:      childCatCode,
		SortOrder: 0,
		Status:    1,
	}
	if !r.CreateProductCategory(ctx, child) {
		t.Fatalf("create child category failed")
	}
	defer hardDeleteRow(ctx, t, "product_categories", "code = $1", childCatCode)
	childEnt := r.GetCategoryByCode(ctx, childCatCode)
	if childEnt == nil {
		t.Fatalf("expected child category persisted")
	}

	if c := r.CountCategoryChildren(ctx, rootEnt.Id); c < 1 {
		t.Errorf("expected at least 1 child of root, got %d", c)
	}

	// ------- 3) products -------
	productIDs := make([]int64, 0, 3)
	for i := 0; i < 3; i++ {
		pcode := fmt.Sprintf("seed_prod_%d_%d", ts, i)
		p := &entity.Product{
			CategoryId:          childEnt.Id,
			ResourceTypeId:      got.Id,
			Name:                fmt.Sprintf("Seed Product %d", i),
			Code:                pcode,
			BillingTypes:        map[string]any{"billing_type": 1},
			SetupFee:            "0",
			MinPurchaseQuantity: 1,
			MaxPurchaseQuantity: 999,
			AutoProvision:       true,
			SortOrder:           0,
			Status:              1,
		}
		if !r.Create(ctx, p) {
			t.Fatalf("create product %d failed", i)
		}
		defer hardDeleteRow(ctx, t, "products", "code = $1", pcode)
		entP := r.FindByCode(ctx, pcode)
		if entP == nil {
			t.Fatalf("expected product %s persisted", pcode)
		}
		productIDs = append(productIDs, entP.Id)

		// ------- 4) spec_template per product -------
		specCode := fmt.Sprintf("seed_spec_%d_%d", ts, i)
		_ = specCode
		ib := pgq.Insert("spec_templates").Columns(
			"product_id", "name", "code", "input_type", "unit", "required", "sort_order", "status",
		).Values(entP.Id, "CPU", specCode, "select", "core", true, 0, int16(1)).Returning("id")
		sqlStr, args, err := ib.SQL()
		if err != nil {
			t.Fatalf("build spec insert sql failed: %v", err)
		}
		if _, err := globals.DB.Pool.Exec(ctx, sqlStr, args...); err != nil {
			t.Fatalf("insert spec_template failed: %v", err)
		}
		defer hardDeleteRow(ctx, t, "spec_templates", "code = $1", specCode)
	}

	// ------- 5) 校验聚合查询 -------
	if c := r.CountProductsInCategory(ctx, childEnt.Id); c < 3 {
		t.Errorf("expected >=3 products in child category, got %d", c)
	}
	if c := r.CountProductsByResourceType(ctx, got.Id); c < 3 {
		t.Errorf("expected >=3 products by resource type, got %d", c)
	}

	// ListPublicProduct 仅返回 status=1 商品
	pub := r.ListPublicProduct(ctx, &ListPublicProductReq{Page: 1, Limit: 50, CategoryId: &childEnt.Id})
	if pub == nil || pub.Count < 3 {
		t.Errorf("expected >=3 public products, got %+v", pub)
	}

	// ListSpecTemplatesByProduct 至少返回 1 条
	if len(r.ListSpecTemplatesByProduct(ctx, productIDs[0])) < 1 {
		t.Errorf("expected >=1 spec_template for product %d", productIDs[0])
	}

	// ListProductCategory 树形扫描
	cats := r.ListProductCategory(ctx, &ListProductCategoryReq{})
	if cats == nil || cats.Count < 2 {
		t.Errorf("expected >=2 categories, got %+v", cats)
	}

	// ListCloudResourceType
	crts := r.ListCloudResourceType(ctx, &ListCloudResourceTypeReq{Page: 1, Limit: 50})
	if crts == nil || crts.Count < 1 {
		t.Errorf("expected >=1 cloud_resource_type, got %+v", crts)
	}
}

// hardDeleteRow 删除测试数据（硬删除以便不留软删痕迹）
func hardDeleteRow(ctx context.Context, t *testing.T, table, where string, args ...any) {
	t.Helper()
	db := pgq.Delete(table).Where(pgq.Expr(where, args...))
	if !postgres.HardDelete(globals.DB.Pool, ctx, db) {
		t.Logf("warn: failed to hard delete from %s where %s", table, where)
	}
}
