package membership_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/shopspring/decimal"
)

func TestNearestCategoryRate(t *testing.T) {
	rates := map[int64]decimal.Decimal{1: decimal.RequireFromString("0.8"), 5: decimal.RequireFromString("0.7")}
	if got := nearestCategoryRate([]int64{5, 1}, rates); got == nil || !got.Equal(decimal.RequireFromString("0.7")) {
		t.Fatalf("子分类自己设了的优先: %v", got)
	}
	if got := nearestCategoryRate([]int64{6, 1}, rates); got == nil || !got.Equal(decimal.RequireFromString("0.8")) {
		t.Fatalf("子分类没设，用一级分类的: %v", got)
	}
	if got := nearestCategoryRate([]int64{9}, rates); got != nil {
		t.Fatalf("都没设: %v", got)
	}
	if got := nearestCategoryRate(nil, rates); got != nil {
		t.Fatalf("没有分类: %v", got)
	}
}

// 真库：给一级分类设的等级折扣，对挂在子分类下的商品生效；子分类自己设了的以子分类为准。
func TestEffectiveRate_ParentCategoryCoversChildren(t *testing.T) {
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
	defer func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}()
	cat := func(name string, parent any) int64 {
		var id int64
		code := fmt.Sprintf("ms_rate_%s_%d", name, ts)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status) VALUES ($1, $2, $2, 1) RETURNING id`,
			parent, code).Scan(&id); err != nil {
			t.Skipf("seed category: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	root := cat("root", nil)
	childA := cat("a", root)
	childB := cat("b", root)
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("ms_rate_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	product := func(name string, categoryID int64) int64 {
		var pid int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee,
			 min_purchase_quantity, max_purchase_quantity, auto_provision, status)
			 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 0, 1, 9, true, 1) RETURNING id`,
			categoryID, rtID, fmt.Sprintf("ms_rate_%s_%d", name, ts)).Scan(&pid); err != nil {
			t.Fatalf("seed product: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
		return pid
	}
	pa := product("pa", childA)
	pb := product("pb", childB)

	// 一个不存在的等级 id，避免撞上库里真实等级的配置
	levelID := ts % 1_000_000_000
	discount := func(categoryID int64, rate string) {
		if _, err := pool.Exec(ctx, `INSERT INTO level_product_discounts (kind, level_id, target_type, target_id, discount)
			VALUES ($1, $2, 2, $3, $4::numeric)`, KindMembership, levelID, categoryID, rate); err != nil {
			t.Fatalf("seed discount: %v", err)
		}
	}
	cleanups = append(cleanups, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM level_product_discounts WHERE kind = $1 AND level_id = $2`, KindMembership, levelID)
	})
	discount(root, "0.8")
	discount(childB, "0.7")

	if got := effectiveRate(ctx, KindMembership, levelID, pa, productCategories(ctx, pa), "0.95"); !got.Equal(decimal.RequireFromString("0.8")) {
		t.Fatalf("子分类 A 没单独设，应吃一级分类的 0.8，got %s", got)
	}
	if got := effectiveRate(ctx, KindMembership, levelID, pb, productCategories(ctx, pb), "0.95"); !got.Equal(decimal.RequireFromString("0.7")) {
		t.Fatalf("子分类 B 自己设了 0.7，got %s", got)
	}
}
