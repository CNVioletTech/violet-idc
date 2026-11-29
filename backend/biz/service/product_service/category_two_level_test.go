package product_service

// 二级分类：层级校验（最多两级）+ 按一级分类筛选时连子分类的商品一起出。
// 真库测试，复用 setupProductTest 的 root → child → 商品 种子；数据库不可用时跳过。

import (
	"context"
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// seedCategory 直接走仓储建分类（绕过 service 校验，用来造历史数据），返回 id。
func seedCategory(t *testing.T, tc *productTestCtx, ctx context.Context, codeVal string, parent int64, sort int) int64 {
	t.Helper()
	cat := &entity.ProductCategory{ParentId: zeronull.Int8(parent), Name: codeVal, Code: codeVal, SortOrder: sort, Status: 1}
	if !repo.NewProductRepo().CreateProductCategory(ctx, cat) {
		t.Fatalf("seed category %s failed", codeVal)
	}
	tc.cleanups = append(tc.cleanups, func() {
		_ = postgres.HardDelete(globals.DB.Pool, ctx, pgq.Delete("product_categories").Where(pgq.Expr("code = ?", codeVal)))
	})
	return cat.Id
}

func findCategory(list []*product.ProductCategoryInfo, id int64) *product.ProductCategoryInfo {
	for _, n := range list {
		if n.Id == id {
			return n
		}
		if hit := findCategory(n.Children, id); hit != nil {
			return hit
		}
	}
	return nil
}

func TestCategoryTwoLevel_Validation(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	// 子分类下不能再建子分类
	grandCode := fmt.Sprintf("svc_cat_grand_%d", tc.ts)
	defer postgres.HardDelete(globals.DB.Pool, ctx, pgq.Delete("product_categories").Where(pgq.Expr("code = ?", grandCode)))
	child := tc.childID
	if _, rc := s.CreateProductCategory(ctx, c, &product.CreateProductCategoryReq{Name: "Grand", Code: grandCode, ParentId: &child}); rc != code.CategoryParentNotTopLevel {
		t.Fatalf("create under child: got %d want %d", rc, code.CategoryParentNotTopLevel)
	}

	// 一级分类下建子分类 + 角标（去首尾空格）
	subCode := fmt.Sprintf("svc_cat_sub_%d", tc.ts)
	defer postgres.HardDelete(globals.DB.Pool, ctx, pgq.Delete("product_categories").Where(pgq.Expr("code = ?", subCode)))
	root := tc.rootID
	badge := "  不限流 "
	if _, rc := s.CreateProductCategory(ctx, c, &product.CreateProductCategoryReq{Name: "Sub", Code: subCode, ParentId: &root, Badge: &badge}); rc != code.ProductSuccess {
		t.Fatalf("create under root: %d", rc)
	}
	list, _ := s.ListProductCategory(ctx, c, &product.ListProductCategoryReq{})
	sub := s.productRepo.GetCategoryByCode(ctx, subCode)
	if sub == nil {
		t.Fatal("sub not created")
	}
	if n := findCategory(list.List, sub.Id); n == nil || n.Badge != "不限流" || n.ParentId != tc.rootID {
		t.Fatalf("sub in tree = %+v", n)
	}

	// 带着子分类的一级分类不能再挂到别的一级下
	otherTop := seedCategory(t, tc, ctx, fmt.Sprintf("svc_cat_top_%d", tc.ts), 0, 0)
	if _, rc := s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{Id: tc.rootID, ParentId: &otherTop}); rc != code.CategoryHasChildrenNoNest {
		t.Fatalf("nest root with children: got %d want %d", rc, code.CategoryHasChildrenNoNest)
	}
	// 没有子分类的一级分类不能挂到二级分类下
	if _, rc := s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{Id: otherTop, ParentId: &child}); rc != code.CategoryParentNotTopLevel {
		t.Fatalf("move under child: got %d want %d", rc, code.CategoryParentNotTopLevel)
	}
	// 子分类换到另一个一级下：可以
	if _, rc := s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{Id: sub.Id, ParentId: &otherTop}); rc != code.ProductSuccess {
		t.Fatalf("move sub to other top: %d", rc)
	}
	// 子分类提成一级：可以
	zero := int64(0)
	if _, rc := s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{Id: sub.Id, ParentId: &zero}); rc != code.ProductSuccess {
		t.Fatalf("lift sub to top: %d", rc)
	}
	// 清除角标
	empty := ""
	if _, rc := s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{Id: sub.Id, Badge: &empty}); rc != code.ProductSuccess {
		t.Fatalf("clear badge: %d", rc)
	}
	if got := s.productRepo.GetCategoryByID(ctx, sub.Id); got == nil || got.Badge != "" || got.ParentId != 0 {
		t.Fatalf("sub after updates = %+v", got)
	}

	// 历史上的第三级：上级没变时照常能改名（编辑表单总会把原 parent_id 带回来）
	legacy := seedCategory(t, tc, ctx, fmt.Sprintf("svc_cat_legacy_%d", tc.ts), tc.childID, 0)
	name := "Legacy Renamed"
	if _, rc := s.UpdateProductCategory(ctx, c, &product.UpdateProductCategoryReq{Id: legacy, Name: &name, ParentId: &child}); rc != code.ProductSuccess {
		t.Fatalf("rename legacy third level: %d", rc)
	}
}

func TestCategoryTwoLevel_ListOrderAsc(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	big := seedCategory(t, tc, ctx, fmt.Sprintf("svc_cat_sort9_%d", tc.ts), 0, 9)
	small := seedCategory(t, tc, ctx, fmt.Sprintf("svc_cat_sort1_%d", tc.ts), 0, 1)
	resp, rc := s.ListProductCategory(ctx, c, &product.ListProductCategoryReq{})
	if rc != code.ProductSuccess {
		t.Fatalf("list: %d", rc)
	}
	pos := map[int64]int{}
	for i, n := range resp.List {
		pos[n.Id] = i
	}
	if pos[small] >= pos[big] {
		t.Fatalf("sort_order 小的应在前: small@%d big@%d", pos[small], pos[big])
	}
}

func hasProduct(list []*product.ProductInfo, id int64) bool {
	for _, p := range list {
		if p.Id == id {
			return true
		}
	}
	return false
}

func TestCategoryTwoLevel_FilterIncludesChildren(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	root, child := tc.rootID, tc.childID
	// 商品挂在子分类上：按一级筛（管理端 / 公开 / 开放 API 同一个公开列表）都能出来
	adm, _ := s.ListProduct(ctx, c, &product.ListProductReq{Page: 1, Limit: 100, CategoryId: &root})
	if adm == nil || !hasProduct(adm.List, tc.prodID) {
		t.Fatalf("admin list by root 应含子分类商品: %+v", adm)
	}
	pub, _ := s.ListPublicProduct(ctx, c, &product.ListPublicProductReq{Page: 1, Limit: 100, CategoryId: &root})
	if pub == nil || !hasProduct(pub.List, tc.prodID) || pub.Count < 1 {
		t.Fatalf("public list by root 应含子分类商品: %+v", pub)
	}
	// 按子分类筛照旧
	pub, _ = s.ListPublicProduct(ctx, c, &product.ListPublicProductReq{Page: 1, Limit: 100, CategoryId: &child})
	if pub == nil || !hasProduct(pub.List, tc.prodID) {
		t.Fatalf("public list by child: %+v", pub)
	}

	// 子分类停用：公开侧按一级筛不再带上它的商品；后台照样能看到整组
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE product_categories SET status = 2 WHERE id = $1`, child); err != nil {
		t.Fatal(err)
	}
	pub, _ = s.ListPublicProduct(ctx, c, &product.ListPublicProductReq{Page: 1, Limit: 100, CategoryId: &root})
	if pub == nil || hasProduct(pub.List, tc.prodID) {
		t.Fatalf("停用子分类的商品不应出现在一级分类下: %+v", pub)
	}
	adm, _ = s.ListProduct(ctx, c, &product.ListProductReq{Page: 1, Limit: 100, CategoryId: &root})
	if adm == nil || !hasProduct(adm.List, tc.prodID) {
		t.Fatalf("后台按一级筛应含停用子分类的商品: %+v", adm)
	}

	// 祖先链：[子, 父]
	if got := s.productRepo.CategoryLineage(ctx, child); len(got) != 2 || got[0] != child || got[1] != root {
		t.Fatalf("lineage = %v", got)
	}
	if got := s.productRepo.CategoryLineage(ctx, root); len(got) != 1 || got[0] != root {
		t.Fatalf("root lineage = %v", got)
	}
}
