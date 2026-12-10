package pricing_service

// 目录起价必须与购买页默认配置同一口径。客户（魔方 V10 转售）：卡片「¥50.25 起」，
// 点进去默认配置（数据盘 0 GB = 不加）是 50.00——起价把区间从 1GB 起的数据盘按 1GB 算进去了。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

func TestEntryPrices_OptionalNumberSpecCountsAsZero(t *testing.T) {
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
	exec := func(sql string, args ...any) {
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}

	var catID, rtID, pid, planID int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`,
		fmt.Sprintf("ep_c_%d", ts)).Scan(&catID); err != nil {
		t.Skipf("seed category: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID) })
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("ep_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
		 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
		 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, '["monthly"]'::jsonb, 0, 1, 99, true, 1) RETURNING id`,
		catID, rtID, fmt.Sprintf("ep_p_%d", ts)).Scan(&pid); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	cleanups = append(cleanups, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
	})
	if err := pool.QueryRow(ctx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		VALUES ($1, '月付', 'prepaid', 'monthly', 50, 'CNY', 0, 1) RETURNING id`, pid).Scan(&planID); err != nil {
		t.Fatalf("seed plan: %v", err)
	}
	cleanups = append(cleanups, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_tiers WHERE pricing_item_id IN (SELECT id FROM pricing_items WHERE plan_id = $1)`, planID)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id = $1`, planID)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE id = $1`, planID)
	})

	// 规格：V10 同步出来的样子
	//   数据盘：数值型，下限 0（= 不加，下单不发这个键），上游区间从 1GB 起，0.25 元/GB
	//   系统盘：数值型，下限 40，档位是相对默认 40GB 的差价
	//   带宽：下拉，10M 是默认档（差价 0），100M +20
	exec(`INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, step, default_value, sort_order, status)
		VALUES ($1, '数据盘', 'data_disk_size', 'number', 'GB', false, 0, 1000, 10, '0', 1, 1),
		       ($1, '系统盘', 'system_disk_size', 'number', 'GB', false, 40, 300, 10, '40', 2, 1),
		       ($1, '带宽', 'bw', 'select', 'Mbps', false, NULL, NULL, NULL, '10', 3, 1)`, pid)
	item := func(code string, minQty int, tiers ...[4]string) {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order, metadata)
			VALUES ($1, $2, $2, 'tiered', 0, 0, $3, 0, '{"source":"upstream"}'::jsonb) RETURNING id`, planID, code, minQty).Scan(&id); err != nil {
			t.Fatalf("seed item: %v", err)
		}
		for _, tr := range tiers {
			var end any
			if tr[1] != "" {
				end = tr[1]
			}
			exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) VALUES ($1, $2, $3, $4, $5)`,
				id, tr[0], end, tr[2], tr[3])
		}
	}
	item("data_disk_size", 0, [4]string{"1", "", "0.25", "0"})
	item("system_disk_size", 0, [4]string{"40", "", "0.1", "-4"})
	item("bw", 1, [4]string{"10", "11", "0", "0"}, [4]string{"100", "101", "0", "20"})

	got := EntryPrices(ctx, []int64{pid})[pid]
	if got.Price != "50.00" {
		t.Fatalf("起价 = %s，购买页默认配置（数据盘 0、系统盘 40、带宽 10M）是 50.00", got.Price)
	}
}

// entryPart 的口径逐条钉住：数值型按最小可选量（与 calculate_price 同一套「0 用 min_quantity」），
// 下拉取最便宜一档，按量 / 固定照旧。
func TestEntryPart(t *testing.T) {
	tier := func(start, end, unit, flat string) entity.PricingTier {
		tr := entity.PricingTier{TierStart: start, UnitPrice: unit, FlatFee: flat}
		if end != "" {
			tr.TierEnd = &end
		}
		return tr
	}
	d := func(s string) *decimal.Decimal { v := money.Parse(s); return &v }
	cases := []struct {
		name string
		it   entryItem
		want string
	}{
		{"数值型下限 0、区间从 1 起：不加 = 0", entryItem{priceType: "tiered", numeric: true, specMin: d("0"),
			tiers: []entity.PricingTier{tier("1", "", "0.25", "0")}}, "0"},
		{"数值型下限 0 但计价项 min_quantity=1：与询价同口径按 1 算", entryItem{priceType: "tiered", numeric: true, specMin: d("0"), minQty: 1,
			tiers: []entity.PricingTier{tier("1", "", "0.25", "0")}}, "0.25"},
		{"数值型下限 40：按 40 算", entryItem{priceType: "tiered", numeric: true, specMin: d("40"),
			tiers: []entity.PricingTier{tier("40", "", "0.1", "-4")}}, "0"},
		{"数值型没配下限：按 min_quantity", entryItem{priceType: "tiered", numeric: true, minQty: 2,
			tiers: []entity.PricingTier{tier("1", "", "3", "0")}}, "6"},
		{"下拉：最便宜一档", entryItem{priceType: "tiered",
			tiers: []entity.PricingTier{tier("10", "11", "0", "5"), tier("100", "101", "0", "20")}}, "5"},
		{"数值型按量、下限 0：0", entryItem{priceType: "per_unit", numeric: true, specMin: d("0"), unit: money.Parse("0.25")}, "0"},
		{"非数值按量：至少 1 份（原口径）", entryItem{priceType: "per_unit", unit: money.Parse("3")}, "3"},
		{"固定", entryItem{priceType: "fixed", unit: money.Parse("7")}, "7"},
	}
	for _, c := range cases {
		if got := entryPart(c.it); !got.Equal(money.Parse(c.want)) {
			t.Errorf("%s: 得 %s，应为 %s", c.name, got, c.want)
		}
	}
}

// 托管卡片：基础价 360/月，「独立 IP」下拉只有一个选项 +40（= 必选），另有一个必选的随周期附加项 +5、
// 一个可选附加项和一个必选的一次性附加项。选购页默认合计 = 360 + 40 + 5 = 405；
// 年付方案 3600 + 40 + 5 更贵，起价取月付。以前官网 / 商店卡片只取 base_price，写的是 ¥360 起。
func TestEntryPrices_RequiredOptionAndAddons(t *testing.T) {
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
	var catID, rtID, pid, monthly, yearly int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`,
		fmt.Sprintf("ep2_c_%d", ts)).Scan(&catID); err != nil {
		t.Skipf("seed category: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID) })
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("ep2_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
		 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
		 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, '["monthly","annually"]'::jsonb, 0, 1, 99, false, 1) RETURNING id`,
		catID, rtID, fmt.Sprintf("ep2_p_%d", ts)).Scan(&pid); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM product_addons WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_tiers WHERE pricing_item_id IN (SELECT pi.id FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
	})
	plan := func(cycle, base string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
			VALUES ($1, $2, 'prepaid', $2, $3, 'CNY', 0, 1) RETURNING id`, pid, cycle, base).Scan(&id); err != nil {
			t.Fatalf("seed plan: %v", err)
		}
		return id
	}
	monthly, yearly = plan("monthly", "360"), plan("annually", "3600")
	exec(`INSERT INTO spec_templates (product_id, name, code, input_type, required, default_value, sort_order, status)
		VALUES ($1, '独立IP(100G)', 'ip', 'select', true, '1', 1, 1)`, pid)
	for _, planID := range []int64{monthly, yearly} {
		var itemID int64
		if err := pool.QueryRow(ctx, `INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order)
			VALUES ($1, 'ip', 'ip', 'tiered', 0, 0, 1, 0) RETURNING id`, planID).Scan(&itemID); err != nil {
			t.Fatalf("seed item: %v", err)
		}
		exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) VALUES ($1, 1, 2, 0, 40)`, itemID)
	}
	exec(`INSERT INTO product_addons (product_id, name, price, billing_type, description, required, sort_order, status) VALUES
		($1, '必选服务费', 5, 1, '', true, 1, 1),
		($1, '可选备份', 30, 1, '', false, 2, 1),
		($1, '必选上架费（一次性）', 200, 3, '', true, 3, 1),
		($1, '停用的必选项', 99, 1, '', true, 4, 2)`, pid)

	got := EntryPrices(ctx, []int64{pid})[pid]
	if got.Price != "405.00" || got.Cycle != "monthly" {
		t.Fatalf("起价 = %s / %s，选购页默认合计是 405.00 / monthly", got.Price, got.Cycle)
	}
	// 没有带周期方案的商品不在结果里（调用方退回 base_price）
	if _, ok := EntryPrices(ctx, []int64{-1})[-1]; ok {
		t.Fatal("不存在的商品不该有起价")
	}
}
