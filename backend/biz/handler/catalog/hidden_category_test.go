package catalog

// 2.6.0.0 跟进 #14：分类停用 / 删除（含上级停用）后，买家侧的目录接口不再列出这个分类下的商品。
// 以前分类列表里没有它、商品列表里却还有（控制台「全部」、概览页推荐里照样列着，点进去才知道不能买）。
// 口径同 product_service.CategoryHidden：上级被删的按一级算，看得见。真库测试，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestBuildOverview_HidesProductsInHiddenCategories(t *testing.T) {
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
		code := fmt.Sprintf("ovh_%d_%d", ts, n)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status, sort_order, deleted_at)
			VALUES ($1, $2, $2, $3, 0, CASE WHEN $4 THEN NOW() END) RETURNING id`, parent, code, status, deleted).Scan(&id); err != nil {
			t.Skipf("seed category: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("ovh_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	sellable := func(categoryID int64) int64 {
		t.Helper()
		n++
		var pid int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
			 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
			 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, '["monthly"]'::jsonb, 0, 1, 99, true, 1) RETURNING id`,
			categoryID, rtID, fmt.Sprintf("ovh_p_%d_%d", ts, n)).Scan(&pid); err != nil {
			t.Fatalf("seed product: %v", err)
		}
		cleanups = append(cleanups, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, pid)
			_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		})
		if _, err := pool.Exec(ctx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
			 VALUES ($1, 'ovh', 'prepaid', 'monthly', 9, 'CNY', 10, 1)`, pid); err != nil {
			t.Fatalf("seed plan: %v", err)
		}
		return pid
	}

	on := cat(nil, 1, false)
	off := cat(nil, 2, false)
	gone := cat(nil, 1, true)
	underOff := cat(off, 1, false)   // 自己启用、上级停用
	deep := cat(underOff, 1, false)  // 隔一级的上级停用
	underGone := cat(gone, 1, false) // 上级被删：按一级算，看得见
	want := map[int64]bool{
		sellable(on):        true,
		sellable(off):       false,
		sellable(gone):      false,
		sellable(underOff):  false,
		sellable(deep):      false,
		sellable(underGone): true,
	}

	out, errCode := buildOverview(ctx)
	if errCode != 0 {
		t.Fatalf("buildOverview: code %d", errCode)
	}
	listed := map[int64]bool{}
	for _, p := range out.Products {
		listed[p.Id] = true
	}
	for pid, visible := range want {
		if listed[pid] != visible {
			t.Errorf("商品 %d：目录里列出 = %v，应为 %v", pid, listed[pid], visible)
		}
	}
	// 分类导航本来就不列看不见的分类；列出来的商品所在分类都要在导航里
	navCat := map[int64]bool{}
	for _, c := range out.Categories {
		navCat[c.Id] = true
	}
	for _, p := range out.Products {
		if want[p.Id] && !navCat[p.CategoryId] {
			t.Errorf("商品 %d 列出来了，它的分类 %d 却不在导航里", p.Id, p.CategoryId)
		}
	}
}
