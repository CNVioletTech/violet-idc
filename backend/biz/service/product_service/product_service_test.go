package product_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// productTestCtx 持有一次测试运行的全部种子数据 ID/编码与 cleanup 钩子。
type productTestCtx struct {
	ts        int64
	crtCode   string
	crtID     int64
	rootCode  string
	rootID    int64
	childCode string
	childID   int64
	prodCode  string
	prodID    int64
	specCode  string
	specID    int64
	cleanups  []func()
}

// setupProductTest 初始化一份独立的测试数据
func setupProductTest(t *testing.T) (*productTestCtx, *ProductService, context.Context, *app.RequestContext) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tc := &productTestCtx{ts: time.Now().UnixNano()}
	tc.crtCode = fmt.Sprintf("svc_crt_%d", tc.ts)
	tc.rootCode = fmt.Sprintf("svc_cat_root_%d", tc.ts)
	tc.childCode = fmt.Sprintf("svc_cat_child_%d", tc.ts)
	tc.prodCode = fmt.Sprintf("svc_prod_%d", tc.ts)
	tc.specCode = fmt.Sprintf("svc_spec_%d", tc.ts)

	r := repo.NewProductRepo()

	crt := &entity.CloudResourceType{
		Code:            tc.crtCode,
		Name:            "Svc Compute",
		ProvisionerType: "svc",
		Status:          1,
	}
	if !r.CreateCloudResourceType(ctx, crt) {
		t.Fatalf("seed create cloud_resource_type failed")
	}
	tc.cleanups = append(tc.cleanups, func() {
		_ = postgres.HardDelete(globals.DB.Pool, ctx,
			pgq.Delete("cloud_resource_types").Where(pgq.Expr("code = ?", tc.crtCode)))
	})
	if got := r.GetCloudResourceTypeByCode(ctx, tc.crtCode); got != nil {
		tc.crtID = got.Id
	}

	root := &entity.ProductCategory{
		ParentId: zeronull.Int8(0),
		Name:     "Svc Root",
		Code:     tc.rootCode,
		Status:   1,
	}
	if !r.CreateProductCategory(ctx, root) {
		t.Fatalf("seed create root category failed")
	}
	tc.cleanups = append(tc.cleanups, func() {
		_ = postgres.HardDelete(globals.DB.Pool, ctx,
			pgq.Delete("product_categories").Where(pgq.Expr("code = ?", tc.rootCode)))
	})
	if got := r.GetCategoryByCode(ctx, tc.rootCode); got != nil {
		tc.rootID = got.Id
	}

	child := &entity.ProductCategory{
		ParentId: zeronull.Int8(tc.rootID),
		Name:     "Svc Child",
		Code:     tc.childCode,
		Status:   1,
	}
	if !r.CreateProductCategory(ctx, child) {
		t.Fatalf("seed create child category failed")
	}
	tc.cleanups = append(tc.cleanups, func() {
		_ = postgres.HardDelete(globals.DB.Pool, ctx,
			pgq.Delete("product_categories").Where(pgq.Expr("code = ?", tc.childCode)))
	})
	if got := r.GetCategoryByCode(ctx, tc.childCode); got != nil {
		tc.childID = got.Id
	}

	p := &entity.Product{
		CategoryId:          tc.childID,
		ResourceTypeId:      tc.crtID,
		Name:                "Svc Product",
		Code:                tc.prodCode,
		BillingTypes:        map[string]any{"billing_type": 1},
		SetupFee:            "0",
		MinPurchaseQuantity: 1,
		MaxPurchaseQuantity: 999,
		AutoProvision:       true,
		Status:              1,
	}
	if !r.Create(ctx, p) {
		t.Fatalf("seed create product failed")
	}
	tc.cleanups = append(tc.cleanups, func() {
		_ = postgres.HardDelete(globals.DB.Pool, ctx,
			pgq.Delete("products").Where(pgq.Expr("code = ?", tc.prodCode)))
	})
	if got := r.FindByCode(ctx, tc.prodCode); got != nil {
		tc.prodID = got.Id
	}

	// 一个规格模板用于详情接口校验
	ib := pgq.Insert("spec_templates").Columns(
		"product_id", "name", "code", "input_type", "unit", "required", "sort_order", "status",
	).Values(tc.prodID, "CPU", tc.specCode, "select", "core", true, 0, int16(1)).Returning("id")
	sqlStr, args, err := ib.SQL()
	if err != nil {
		t.Fatalf("seed build spec insert: %v", err)
	}
	row := globals.DB.Pool.QueryRow(ctx, sqlStr, args...)
	if err := row.Scan(&tc.specID); err != nil {
		t.Fatalf("seed insert spec_template failed: %v", err)
	}
	tc.cleanups = append(tc.cleanups, func() {
		_ = postgres.HardDelete(globals.DB.Pool, ctx,
			pgq.Delete("spec_templates").Where(pgq.Expr("code = ?", tc.specCode)))
	})

	return tc, s, ctx, c
}

func teardownProductTest(tc *productTestCtx) {
	for i := len(tc.cleanups) - 1; i >= 0; i-- {
		tc.cleanups[i]()
	}
}

// ===================== CloudResourceType =====================

func TestProductService_ListCloudResourceType(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	resp, codeRet := s.ListCloudResourceType(ctx, c, &product.ListCloudResourceTypeReq{Page: 1, Limit: 50})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}
	if resp == nil || resp.Count < 1 {
		t.Fatalf("expected at least 1 cloud_resource_type, got %+v", resp)
	}
}

func TestProductService_CreateCloudResourceType(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	newCode := fmt.Sprintf("svc_crt_new_%d", tc.ts)
	defer postgres.HardDelete(globals.DB.Pool, ctx,
		pgq.Delete("cloud_resource_types").Where(pgq.Expr("code = ?", newCode)))

	_, codeRet := s.CreateCloudResourceType(ctx, c, &product.CreateCloudResourceTypeReq{
		Name: "New",
		Code: newCode,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}

	// 重复编码
	_, codeRet = s.CreateCloudResourceType(ctx, c, &product.CreateCloudResourceTypeReq{
		Name: "Dup",
		Code: newCode,
	})
	if codeRet != code.CloudResourceTypeAlreadyExists {
		t.Fatalf("expected duplicate err, got code=%d", codeRet)
	}
}

func TestProductService_UpdateCloudResourceType(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	newName := "Updated"
	_, codeRet := s.UpdateCloudResourceType(ctx, c, &product.UpdateCloudResourceTypeReq{
		Id:   tc.crtID,
		Name: &newName,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}

	// 不存在 ID
	_, codeRet = s.UpdateCloudResourceType(ctx, c, &product.UpdateCloudResourceTypeReq{
		Id:   -1,
		Name: &newName,
	})
	if codeRet != code.CloudResourceTypeNotFound {
		t.Fatalf("expected not-found err, got code=%d", codeRet)
	}
}

func TestProductService_DeleteCloudResourceType(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	// 当前 CRT 仍被商品引用，应当拒绝
	_, codeRet := s.DeleteCloudResourceType(ctx, c, &product.DeleteCloudResourceTypeReq{Id: tc.crtID})
	if codeRet != code.CloudResourceTypeInUse {
		t.Fatalf("expected in-use err, got code=%d", codeRet)
	}

	// 不存在
	_, codeRet = s.DeleteCloudResourceType(ctx, c, &product.DeleteCloudResourceTypeReq{Id: -1})
	if codeRet != code.CloudResourceTypeNotFound {
		t.Fatalf("expected not-found err, got code=%d", codeRet)
	}
}

// ===================== ProductCategory =====================

func TestProductService_ListProductCategory(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	resp, codeRet := s.ListProductCategory(ctx, c, &product.ListProductCategoryReq{})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}
	if resp == nil || resp.Count < 1 {
		t.Fatalf("expected at least 1 category, got %+v", resp)
	}
}

func TestProductService_CreateProductCategory(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	newCode := fmt.Sprintf("svc_cat_new_%d", tc.ts)
	defer postgres.HardDelete(globals.DB.Pool, ctx,
		pgq.Delete("product_categories").Where(pgq.Expr("code = ?", newCode)))

	parentID := tc.rootID
	_, codeRet := s.CreateProductCategory(ctx, c, &product.CreateProductCategoryReq{
		Name:     "New Cat",
		Code:     newCode,
		ParentId: &parentID,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}

	// 不存在的父级
	bogus := int64(-1)
	bogusCode := fmt.Sprintf("svc_cat_bogus_%d", tc.ts)
	_, codeRet = s.CreateProductCategory(ctx, c, &product.CreateProductCategoryReq{
		Name:     "Bogus",
		Code:     bogusCode,
		ParentId: &bogus,
	})
	if codeRet != code.ProductCategoryInvalidParent {
		t.Fatalf("expected invalid-parent err, got code=%d", codeRet)
	}
}

func TestProductService_UpdateProductCategory(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	newName := "Renamed"
	_, codeRet := s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{
		Id:   tc.childID,
		Name: &newName,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}

	// 不能把分类改到自身作为父级（循环）
	self := tc.rootID
	_, codeRet = s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{
		Id:       tc.rootID,
		ParentId: &self,
	})
	if codeRet != code.CategoryCycleDetected {
		t.Fatalf("expected cycle err, got code=%d", codeRet)
	}

	// 不能把根挂到自己的子孙下
	descendant := tc.childID
	_, codeRet = s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{
		Id:       tc.rootID,
		ParentId: &descendant,
	})
	if codeRet != code.CategoryCycleDetected {
		t.Fatalf("expected cycle err for descendant, got code=%d", codeRet)
	}
}

func TestProductService_DeleteProductCategory(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	// child 下挂着商品 → 拒绝
	_, codeRet := s.DeleteProductCategory(ctx, c, &product.DeleteProductCategoryReq{Id: tc.childID})
	if codeRet != code.CategoryHasProducts {
		t.Fatalf("expected has-products err, got code=%d", codeRet)
	}

	// root 下挂着 child → 拒绝
	_, codeRet = s.DeleteProductCategory(ctx, c, &product.DeleteProductCategoryReq{Id: tc.rootID})
	if codeRet != code.CategoryHasChildren {
		t.Fatalf("expected has-children err, got code=%d", codeRet)
	}

	// 不存在
	_, codeRet = s.DeleteProductCategory(ctx, c, &product.DeleteProductCategoryReq{Id: -1})
	if codeRet != code.ProductCategoryNotFound {
		t.Fatalf("expected not-found err, got code=%d", codeRet)
	}
}

// ===================== Product =====================

func TestProductService_ListProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	cid := tc.childID
	resp, codeRet := s.ListProduct(ctx, c, &product.ListProductReq{
		Page: 1, Limit: 50, CategoryId: &cid,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}
	if resp == nil || resp.Count < 1 {
		t.Fatalf("expected at least 1 product, got %+v", resp)
	}
}

func TestProductService_GetProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	resp, codeRet := s.GetProduct(ctx, c, &product.GetProductReq{Id: tc.prodID})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}
	if resp == nil || resp.Product == nil || resp.Product.Id != tc.prodID {
		t.Fatalf("unexpected detail: %+v", resp)
	}
	if len(resp.SpecTemplates) < 1 {
		t.Errorf("expected >=1 spec_template, got %d", len(resp.SpecTemplates))
	}

	_, codeRet = s.GetProduct(ctx, c, &product.GetProductReq{Id: -1})
	if codeRet != code.ProductNotFound {
		t.Fatalf("expected not-found err, got code=%d", codeRet)
	}
}

func TestProductService_CreateProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	newCode := fmt.Sprintf("svc_prod_new_%d", tc.ts)
	defer postgres.HardDelete(globals.DB.Pool, ctx,
		pgq.Delete("products").Where(pgq.Expr("code = ?", newCode)))

	_, codeRet := s.CreateProduct(ctx, c, &product.CreateProductReq{
		Name:           "New Product",
		Code:           newCode,
		CategoryId:     tc.childID,
		ResourceTypeId: tc.crtID,
		BillingType:    1,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}

	// 重复 code
	dupCode := fmt.Sprintf("svc_prod_dup_%d", tc.ts)
	_ = dupCode
	_, codeRet = s.CreateProduct(ctx, c, &product.CreateProductReq{
		Name:           "Dup",
		Code:           newCode,
		CategoryId:     tc.childID,
		ResourceTypeId: tc.crtID,
		BillingType:    1,
	})
	if codeRet != code.ProductAlreadyExists {
		t.Fatalf("expected dup err, got code=%d", codeRet)
	}

	// 无效分类
	_, codeRet = s.CreateProduct(ctx, c, &product.CreateProductReq{
		Name:           "Bad Cat",
		Code:           fmt.Sprintf("svc_prod_badcat_%d", tc.ts),
		CategoryId:     -1,
		ResourceTypeId: tc.crtID,
		BillingType:    1,
	})
	if codeRet != code.ProductInvalidCategory {
		t.Fatalf("expected invalid-category err, got code=%d", codeRet)
	}

	// 无效资源类型
	_, codeRet = s.CreateProduct(ctx, c, &product.CreateProductReq{
		Name:           "Bad RT",
		Code:           fmt.Sprintf("svc_prod_badrt_%d", tc.ts),
		CategoryId:     tc.childID,
		ResourceTypeId: -1,
		BillingType:    1,
	})
	if codeRet != code.ProductInvalidResource {
		t.Fatalf("expected invalid-resource err, got code=%d", codeRet)
	}
}

func TestProductService_UpdateProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	newName := "Updated Product"
	_, codeRet := s.UpdateProduct(ctx, c, &product.UpdateProductReq{
		Id:   tc.prodID,
		Name: &newName,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}

	_, codeRet = s.UpdateProduct(ctx, c, &product.UpdateProductReq{Id: -1, Name: &newName})
	if codeRet != code.ProductNotFound {
		t.Fatalf("expected not-found err, got code=%d", codeRet)
	}
}

func TestProductService_DeleteProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	// 创建一个临时商品再删除
	pcode := fmt.Sprintf("svc_prod_del_%d", tc.ts)
	r := repo.NewProductRepo()
	if !r.Create(ctx, &entity.Product{
		CategoryId: tc.childID, ResourceTypeId: tc.crtID,
		Name: "ToDelete", Code: pcode,
		BillingTypes:        map[string]any{"billing_type": 1},
		SetupFee:            "0",
		MinPurchaseQuantity: 1, MaxPurchaseQuantity: 999, AutoProvision: true, Status: 1,
	}) {
		t.Fatalf("seed delete-target failed")
	}
	defer postgres.HardDelete(globals.DB.Pool, ctx,
		pgq.Delete("products").Where(pgq.Expr("code = ?", pcode)))
	target := r.FindByCode(ctx, pcode)
	if target == nil {
		t.Fatalf("seed lookup delete-target failed")
	}

	_, codeRet := s.DeleteProduct(ctx, c, &product.DeleteProductReq{Id: target.Id})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}

	_, codeRet = s.DeleteProduct(ctx, c, &product.DeleteProductReq{Id: -1})
	if codeRet != code.ProductNotFound {
		t.Fatalf("expected not-found err, got code=%d", codeRet)
	}
}

// ===================== Public APIs =====================

func TestProductService_ListPublicProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	cid := tc.childID
	resp, codeRet := s.ListPublicProduct(ctx, c, &product.ListPublicProductReq{
		Page: 1, Limit: 50, CategoryId: &cid,
	})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}
	if resp == nil || resp.Count < 1 {
		t.Fatalf("expected at least 1 public product, got %+v", resp)
	}
}

func TestProductService_GetPublicProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	resp, codeRet := s.GetPublicProduct(ctx, c, &product.GetProductReq{Id: tc.prodID})
	if codeRet != code.ProductSuccess {
		t.Fatalf("expected success, got code=%d", codeRet)
	}
	if resp == nil || resp.Product == nil || resp.Product.Id != tc.prodID {
		t.Fatalf("unexpected public detail: %+v", resp)
	}

	// 不存在
	_, codeRet = s.GetPublicProduct(ctx, c, &product.GetProductReq{Id: -1})
	if codeRet != code.ProductNotFound {
		t.Fatalf("expected not-found err, got code=%d", codeRet)
	}

	// 下架商品: 临时把状态改为 2 后访问，应返回 ProductOffline
	r := repo.NewProductRepo()
	p := r.FindByID(ctx, tc.prodID)
	if p == nil {
		t.Fatalf("re-find seed product failed")
	}
	p.Status = 2
	if !r.Update(ctx, p) {
		t.Fatalf("offline switch failed")
	}
	_, codeRet = s.GetPublicProduct(ctx, c, &product.GetProductReq{Id: tc.prodID})
	if codeRet != code.ProductOffline {
		t.Fatalf("expected offline err, got code=%d", codeRet)
	}
}
