package zjmfcompat

// 2.6.0.0 跟进 #14：下游魔方拉的商品列表（GET /zjmf/api/v1/product）不再列出分类被删 / 停用 / 上级停用的商品
// （这些商品下游下单本来就会被拦回「商品不可购买」）。按编号取详情照旧（已代理的商品同步信息用）。真库测试。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestDownstreamProductListHidesHiddenCategories(t *testing.T) {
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
		code := fmt.Sprintf("zjh_%d_%d", ts, n)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status, sort_order, deleted_at)
			VALUES ($1, $2, $2, $3, 0, CASE WHEN $4 THEN NOW() END) RETURNING id`, parent, code, status, deleted).Scan(&id); err != nil {
			t.Skipf("seed category: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("zjh_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	onSale := func(categoryID int64) int64 {
		t.Helper()
		n++
		var pid int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
			 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
			categoryID, rtID, fmt.Sprintf("zjh_p_%d_%d", ts, n)).Scan(&pid); err != nil {
			t.Fatalf("seed product: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
		return pid
	}
	on := cat(nil, 1, false)
	off := cat(nil, 2, false)
	gone := cat(nil, 1, true)
	underOff := cat(off, 1, false)
	pOn, pOff, pGone, pUnderOff := onSale(on), onSale(off), onSale(gone), onSale(underOff)

	listed := map[int64]bool{}
	for _, p := range listProducts(ctx) {
		listed[p.ID] = true
	}
	if !listed[pOn] {
		t.Errorf("启用分类里的商品 %d 应列出", pOn)
	}
	for _, pid := range []int64{pOff, pGone, pUnderOff} {
		if listed[pid] {
			t.Errorf("分类看不见的商品 %d 不该列给下游", pid)
		}
	}
	if loadProduct(ctx, pOff) == nil {
		t.Error("按编号取详情照旧（已代理的商品要能同步信息）")
	}
}
