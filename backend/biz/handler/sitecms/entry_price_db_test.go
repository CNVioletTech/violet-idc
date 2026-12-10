package sitecms

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 官网商品卡的起价要和选购页默认合计一致：基础价 360/月 + 只有一个选项的「独立 IP」+40 = 400。
// 以前只取 base_price，卡片写「¥360 起」。数据库不可用时跳过。
func TestStorefrontCardPriceCountsRequiredOption(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	var catID, rtID, pid, planID, itemID, bare int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`,
		fmt.Sprintf("sfp_c_%d", ts)).Scan(&catID); err != nil {
		t.Skipf("seed category: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID) })
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("sfp_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	newProduct := func(name string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
			 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
			 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, '["monthly"]'::jsonb, 0, 1, 99, false, 1) RETURNING id`,
			catID, rtID, name).Scan(&id); err != nil {
			t.Fatalf("seed product: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM pricing_tiers WHERE pricing_item_id IN (SELECT pi.id FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1)`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, id)
		})
		return id
	}
	pid = newProduct(fmt.Sprintf("sfp_p_%d", ts))
	if err := pool.QueryRow(ctx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		VALUES ($1, '月付', 'prepaid', 'monthly', 360, 'CNY', 0, 1) RETURNING id`, pid).Scan(&planID); err != nil {
		t.Fatalf("seed plan: %v", err)
	}
	exec(`INSERT INTO spec_templates (product_id, name, code, input_type, required, default_value, sort_order, status)
		VALUES ($1, '独立IP(100G)', 'ip', 'select', true, '1', 1, 1)`, pid)
	if err := pool.QueryRow(ctx, `INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order)
		VALUES ($1, 'ip', 'ip', 'tiered', 0, 0, 1, 0) RETURNING id`, planID).Scan(&itemID); err != nil {
		t.Fatalf("seed item: %v", err)
	}
	exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) VALUES ($1, 1, 2, 0, 40)`, itemID)
	// 方案没填周期的商品：没有「起价」口径，照旧退回最低 base_price
	bare = newProduct(fmt.Sprintf("sfp_b_%d", ts))
	exec(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		VALUES ($1, '面议', 'prepaid', '', 88, 'CNY', 0, 1)`, bare)

	for name, items := range map[string][]homeProductItem{
		"按编号取（热门 / 核心产品 / 活动）": productsByIDs(ctx, []int64{pid, bare}),
		"按分类取（云服务能力区 / 产品列表）":  productsInCategories(ctx, []int64{catID}),
	} {
		got := map[int64]homeProductItem{}
		for _, it := range items {
			got[it.Id] = it
		}
		if p := got[pid]; p.Price != "400" || p.Cycle != "月" {
			t.Errorf("%s: 起价 = %q / %q，选购页默认合计是 400 / 月", name, p.Price, p.Cycle)
		}
		if b := got[bare]; b.Price != "88" {
			t.Errorf("%s: 没有带周期方案的商品应退回 base_price 88，得 %q", name, b.Price)
		}
	}
}
