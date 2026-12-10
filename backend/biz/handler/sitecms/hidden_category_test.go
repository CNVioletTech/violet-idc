package sitecms

// 2.6.0.0 跟进 #14：官网（首页热门推荐 / 核心产品 / 分类区 / 最新产品 / 活动页按编号取）不再展示分类被删、
// 停用或上级停用的商品；后台白名单里勾的分类自己启用、上级停用的，整组不展示。真库测试，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestStorefrontHidesProductsInHiddenCategories(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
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
		code := fmt.Sprintf("sfh_%d_%d", ts, n)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status, sort_order, deleted_at)
			VALUES ($1, $2, $2, $3, 0, CASE WHEN $4 THEN NOW() END) RETURNING id`, parent, code, status, deleted).Scan(&id); err != nil {
			t.Skipf("seed category: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("sfh_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	onSale := func(categoryID int64) int64 {
		t.Helper()
		n++
		var pid int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
			 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
			categoryID, rtID, fmt.Sprintf("sfh_p_%d_%d", ts, n)).Scan(&pid); err != nil {
			t.Fatalf("seed product: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
		return pid
	}
	ids := func(items []homeProductItem) map[int64]bool {
		out := map[int64]bool{}
		for _, it := range items {
			out[it.Id] = true
		}
		return out
	}

	on := cat(nil, 1, false)
	off := cat(nil, 2, false)
	gone := cat(nil, 1, true)
	underOff := cat(off, 1, false)
	pOn, pOff, pGone, pUnderOff := onSale(on), onSale(off), onSale(gone), onSale(underOff)

	// 热门推荐 / 核心产品 / 活动页：运营按编号勾的
	got := ids(productsByIDs(ctx, []int64{pOn, pOff, pGone, pUnderOff}))
	if !got[pOn] || got[pOff] || got[pGone] || got[pUnderOff] || len(got) != 1 {
		t.Errorf("按编号取只应剩启用分类里的 %d，得到 %v", pOn, got)
	}
	// 分类区 / 最新产品：调用方给的分类编号里混进了看不见的
	all := []int64{on, off, gone, underOff}
	if got := ids(productsInCategories(ctx, all)); !got[pOn] || len(got) != 1 {
		t.Errorf("按分类取只应剩 %d，得到 %v", pOn, got)
	}
	if got := ids(latestProducts(ctx, all, 10)); !got[pOn] || len(got) != 1 {
		t.Errorf("最新产品只应剩 %d，得到 %v", pOn, got)
	}
	// 白名单里勾的分类：自己启用、上级停用 → 整组不展示
	if _, _, _, ok := loadCategorySubtree(ctx, underOff); ok {
		t.Error("上级停用的分类不该上官网")
	}
	if _, _, _, ok := loadCategorySubtree(ctx, on); !ok {
		t.Error("启用的分类应能上官网")
	}
}
