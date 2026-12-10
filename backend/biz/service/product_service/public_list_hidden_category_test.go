package product_service

// 2.6.0.0 跟进 #14：买家侧公开商品列表（GET /api/v1/products，开放接口 /api/open/v1/products、独立商店、
// 经典版控制台选购同一个 handler）不再列出分类被删 / 停用 / 上级停用的商品；按这种分类筛选也是空。
// 后台商品列表（代客下单选商品用的就是它）照旧全列。真库测试，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
)

func TestListPublicProductHidesHiddenCategories(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	prefix := fmt.Sprintf("plh%d", ts)
	var cleanups []func()
	t.Cleanup(func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	})
	n := 0
	cat := func(parent any, status int, deleted bool) int64 {
		t.Helper()
		n++
		var id int64
		code := fmt.Sprintf("%s_c%d", prefix, n)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status, sort_order, deleted_at)
			VALUES ($1, $2, $2, $3, 0, CASE WHEN $4 THEN NOW() END) RETURNING id`, parent, code, status, deleted).Scan(&id); err != nil {
			t.Skipf("seed category: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		prefix+"_rt").Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	onSale := func(categoryID int64) int64 {
		t.Helper()
		n++
		var pid int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
			 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
			categoryID, rtID, fmt.Sprintf("%s_p%d", prefix, n)).Scan(&pid); err != nil {
			t.Fatalf("seed product: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
		return pid
	}

	on := cat(nil, 1, false)
	off := cat(nil, 2, false)
	gone := cat(nil, 1, true)
	underOn := cat(on, 1, false)
	underOff := cat(off, 1, false)
	underGone := cat(gone, 1, false) // 上级被删：按一级算，看得见
	pOn, pOff, pGone := onSale(on), onSale(off), onSale(gone)
	pUnderOn, pUnderOff, pUnderGone := onSale(underOn), onSale(underOff), onSale(underGone)

	list := func(categoryID *int64) map[int64]bool {
		t.Helper()
		name := prefix
		resp, _ := Get().ListPublicProduct(ctx, nil, &product.ListPublicProductReq{Page: 1, Limit: 100, Name: &name, CategoryId: categoryID})
		got := map[int64]bool{}
		for _, p := range resp.List {
			got[p.Id] = true
		}
		if int(resp.Count) != len(got) {
			t.Errorf("总数 %d 和列表 %d 条对不上（分页会错）", resp.Count, len(got))
		}
		return got
	}
	check := func(label string, got map[int64]bool, want ...int64) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s：列出 %d 个，应为 %d 个（%v）", label, len(got), len(want), got)
		}
		for _, id := range want {
			if !got[id] {
				t.Errorf("%s：应列出商品 %d", label, id)
			}
		}
	}
	check("不筛分类", list(nil), pOn, pUnderOn, pUnderGone)
	check("筛启用的一级（含子分类）", list(&on), pOn, pUnderOn)
	check("筛停用的一级", list(&off))
	check("筛上级停用的二级", list(&underOff))
	check("筛上级被删的二级", list(&underGone), pUnderGone)

	// 后台商品列表（代客下单选商品）照旧：停用 / 删除分类里的商品都在
	name := prefix
	admin := repo.NewProductRepo().ListProductAdmin(ctx, &repo.ProductFindListReq{Page: 1, Limit: 100, Name: &name}, repo.ProductSourceFilter{})
	got := map[int64]bool{}
	for _, p := range admin.List {
		got[p.Id] = true
	}
	check("后台商品列表", got, pOn, pOff, pGone, pUnderOn, pUnderOff, pUnderGone)
}
