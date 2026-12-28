package pricing_service

// 新购选到没有配置价格的数量（没命中任何阶梯、也没有兜底单价）要拒，不能按 0 元卖；
// 已有机器的续费试算、升降配不拒——机器已经在用，拦下来等于不让客户续。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"

	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

type unpricedEnv struct {
	t    *testing.T
	ctx  context.Context
	pid  int64
	plan int64
}

// setupUnpriced 基础价 50；「独立IP」1-200 个，只给 1-100 配了每个 5 元；「数据盘」0-500，10 起每 GB 1 元。
func setupUnpriced(t *testing.T) *unpricedEnv {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	e := &unpricedEnv{t: t, ctx: ctx}
	ts := time.Now().UnixNano()
	var cat, rt int64
	one := func(dst *int64, sql string, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	one(&cat, `INSERT INTO product_categories (name, code, status, created_at, updated_at) VALUES ('unpriced', $1, 1, NOW(), NOW()) RETURNING id`, fmt.Sprintf("unpriced-%d", ts))
	one(&rt, `INSERT INTO cloud_resource_types (code, name, provisioner_type, status, created_at, updated_at) VALUES ($1, 'unpriced', 'manual', 1, NOW(), NOW()) RETURNING id`, fmt.Sprintf("unpriced-%d", ts))
	one(&e.pid, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		VALUES ($1, $2, 'unpriced', $3, '{"billing_type":1}'::jsonb, 0, 1, 10, true, 0, 1) RETURNING id`, cat, rt, fmt.Sprintf("unpriced-%d", ts))
	one(&e.plan, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, priority, status, created_at, updated_at)
		VALUES ($1, '月付', 'prepaid', 'monthly', 50, 1, 1, NOW(), NOW()) RETURNING id`, e.pid)
	t.Cleanup(func() {
		bg := context.Background()
		for _, q := range []string{
			`DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`,
			`DELETE FROM pricing_plans WHERE product_id = $1`,
			`DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`,
			`DELETE FROM spec_templates WHERE product_id = $1`,
			`DELETE FROM products WHERE id = $1`,
		} {
			_, _ = pool.Exec(bg, q, e.pid)
		}
		_, _ = pool.Exec(bg, `DELETE FROM cloud_resource_types WHERE id = $1`, rt)
		_, _ = pool.Exec(bg, `DELETE FROM product_categories WHERE id = $1`, cat)
	})
	var id int64
	one(&id, `INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, default_value, sort_order, status, created_at, updated_at)
		VALUES ($1, '独立IP', 'ipn', 'slider', '个', false, 1, 200, '1', 0, 1, NOW(), NOW()) RETURNING id`, e.pid)
	one(&id, `INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, step, default_value, sort_order, status, created_at, updated_at)
		VALUES ($1, '数据盘', 'disk', 'number', 'GB', false, 0, 500, 10, '0', 1, 1, NOW(), NOW()) RETURNING id`, e.pid)
	e.item("ipn", "独立IP", "个", "0", 0, "1", "101", "5")
	e.item("disk", "数据盘", "GB", "0", 0, "10", nil, "1")
	return e
}

func (e *unpricedEnv) item(spec, name, unit, fallback string, minQty int, start string, end any, price string) {
	e.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order)
		VALUES ($1, $2, $3, 'tiered', $4::numeric, 0, $5, $6, 0) RETURNING id`, e.plan, spec, name, fallback, minQty, unit).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	if _, err := globals.DB.Pool.Exec(e.ctx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) VALUES ($1, $2::numeric, $3::numeric, $4::numeric, 0)`,
		id, start, end, price); err != nil {
		e.t.Fatal(err)
	}
}

func (e *unpricedEnv) req(specs map[string]any) *pricing.CalculatePriceReq {
	e.t.Helper()
	st, err := structpb.NewStruct(specs)
	if err != nil {
		e.t.Fatal(err)
	}
	cyc, q := int32(1), int32(1)
	return &pricing.CalculatePriceReq{ProductId: e.pid, Specs: st, BillingType: 1, BillingCycle: &cyc, Quantity: &q}
}

func TestPurchaseRejectsUnpricedQuantity(t *testing.T) {
	e := setupUnpriced(t)
	s := Get()
	resolved, rc := s.ResolvePlan(e.ctx, e.pid, 1, 1)
	if rc != code.PricingSuccess {
		t.Fatal(rc)
	}
	for _, way := range []struct {
		name string
		calc func(ctx context.Context, specs map[string]any) (*pricing.CalculatePriceResp, int)
	}{
		{"选购试算", func(ctx context.Context, m map[string]any) (*pricing.CalculatePriceResp, int) {
			return s.PurchaseQuote(ctx, app.NewContext(0), e.req(m))
		}},
		{"下单、购物车", func(ctx context.Context, m map[string]any) (*pricing.CalculatePriceResp, int) {
			return s.CalculateWithPlan(ctx, app.NewContext(0), e.req(m), resolved)
		}},
	} {
		t.Run(way.name, func(t *testing.T) {
			ctx := errdetail.With(e.ctx)
			resp, rc := way.calc(ctx, map[string]any{"ipn": "150"})
			if rc != code.InvalidSpecs {
				t.Errorf("150 个 IP 没有配价格，应拒：code=%d 价=%s", rc, resp.GetFinalPrice())
			}
			if d := errdetail.Get(ctx); !strings.Contains(d, "独立IP") || !strings.Contains(d, "150个") {
				t.Errorf("要说清楚是哪一项：%q", d)
			}
			// 对照：配了价的、选 0 的、没带的都照常
			for _, c := range []struct {
				specs map[string]any
				want  string
			}{
				{map[string]any{"ipn": "100"}, "550.00"},
				{map[string]any{"ipn": "1", "disk": "0"}, "55.00"},
				{map[string]any{"ipn": "1", "disk": "20"}, "75.00"},
			} {
				if resp, rc := way.calc(e.ctx, c.specs); rc != code.PricingSuccess || resp.FinalPrice != c.want {
					t.Errorf("%v 应 %s：code=%d 价=%s", c.specs, c.want, rc, resp.GetFinalPrice())
				}
			}
		})
	}
}

// 数量排在第一段之前、又选得到的是「前几个免费」，按 0 元放行；中间、结尾、超范围、下拉的档位没配价的照拒。
func TestPurchaseAllowsFreeQuantityBeforeFirstTier(t *testing.T) {
	e := setupUnpriced(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := globals.DB.Pool.Exec(e.ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// 「免费几个」1-50，前 2 个免费，3-10 个 2 元一个，21-40 个 1 元一个；中间 11-20、结尾 41-50 没配
	exec(`INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, default_value, sort_order, status, created_at, updated_at)
		VALUES ($1, '快照', 'snap', 'slider', '个', false, 1, 50, '1', 2, 1, NOW(), NOW())`, e.pid)
	e.item("snap", "快照", "个", "0", 0, "3", "11", "2")
	exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) SELECT id, 21, 41, 1, 0 FROM pricing_items WHERE plan_id = $1 AND spec_code = 'snap'`, e.plan)
	// 「CPU」1、2 核，只给 2 核配了价
	exec(`WITH s AS (INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, default_value, sort_order, status, created_at, updated_at)
		VALUES ($1, 'CPU', 'cpu', 'select', '', false, '2', 3, 1, NOW(), NOW()) RETURNING id)
		INSERT INTO spec_options (template_id, label, value, sort_order, status) SELECT id, v || '核', v, v::int, 1 FROM s, unnest(ARRAY['1','2']) v`, e.pid)
	e.item("cpu", "CPU", "", "0", 1, "2", nil, "0")
	// 「备份」一档都没配
	exec(`INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, default_value, sort_order, status, created_at, updated_at)
		VALUES ($1, '备份', 'bak', 'number', '份', false, 0, 5, '0', 4, 1, NOW(), NOW())`, e.pid)
	e.item("bak", "备份", "份", "0", 0, "1", nil, "1")
	exec(`DELETE FROM pricing_tiers WHERE pricing_item_id IN (SELECT id FROM pricing_items WHERE plan_id = $1 AND spec_code = 'bak')`, e.plan)

	for _, c := range []struct {
		name  string
		specs map[string]any
		want  string // 空 = 应拒
	}{
		{"前 2 个免费", map[string]any{"ipn": "1", "snap": "1"}, "55.00"},
		{"默认就是免费的那一个", map[string]any{"ipn": "1"}, "55.00"},
		{"第 3 个开始收钱", map[string]any{"ipn": "1", "snap": "3"}, "61.00"},
		{"后面配了价的一段", map[string]any{"ipn": "1", "snap": "21"}, "76.00"},
		{"中间没配价", map[string]any{"ipn": "1", "snap": "15"}, ""},
		{"结尾没配价", map[string]any{"ipn": "1", "snap": "45"}, ""},
		{"比范围还小", map[string]any{"ipn": "1", "snap": "0.5"}, ""},
		{"不在刻度上", map[string]any{"ipn": "1", "disk": "3"}, ""},
		{"下拉里比第一档还小的档位", map[string]any{"ipn": "1", "cpu": "1"}, ""},
		{"一档都没配", map[string]any{"ipn": "1", "bak": "1"}, ""},
	} {
		resp, rc := Get().PurchaseQuote(e.ctx, app.NewContext(0), e.req(c.specs))
		switch {
		case c.want == "" && rc != code.InvalidSpecs:
			t.Errorf("%s：应拒，code=%d 价=%s", c.name, rc, resp.GetFinalPrice())
		case c.want != "" && (rc != code.PricingSuccess || resp.FinalPrice != c.want):
			t.Errorf("%s：应 %s，code=%d 价=%s", c.name, c.want, rc, resp.GetFinalPrice())
		}
	}
	// 规格停用了（选不到）的不放行
	exec(`UPDATE spec_templates SET status = 0 WHERE product_id = $1 AND code = 'snap'`, e.pid)
	resolved, _ := Get().ResolvePlan(e.ctx, e.pid, 1, 1)
	if resp, rc := Get().CalculateWithPlan(e.ctx, app.NewContext(0), e.req(map[string]any{"ipn": "1", "snap": "1"}), resolved); rc == code.PricingSuccess && resp.FinalPrice != "55.00" {
		t.Errorf("停用的规格：code=%d 价=%s", rc, resp.GetFinalPrice())
	}
}

// 兜底单价不是 0（运营写的就是「没命中阶梯按单价」）的照常卖。
func TestPurchaseKeepsFallbackUnitPrice(t *testing.T) {
	e := setupUnpriced(t)
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE pricing_items SET unit_price = 3 WHERE plan_id = $1 AND spec_code = 'ipn'`, e.plan); err != nil {
		t.Fatal(err)
	}
	if resp, rc := Get().PurchaseQuote(e.ctx, app.NewContext(0), e.req(map[string]any{"ipn": "150"})); rc != code.PricingSuccess || resp.FinalPrice != "500.00" {
		t.Errorf("150 × 3 + 50 应 500：code=%d 价=%s", rc, resp.GetFinalPrice())
	}
}

// 机器上已经是 150 个 IP（以前按 0 元卖出去的）：算现价、加数据盘都不能被拦。
func TestExistingMachineWithUnpricedQuantityNotRejected(t *testing.T) {
	e := setupUnpriced(t)
	if resp, rc := Get().CalculatePrice(e.ctx, app.NewContext(0), e.req(map[string]any{"ipn": "150"})); rc != code.PricingSuccess || resp.FinalPrice != "50.00" {
		t.Errorf("已有机器算价不该拒：code=%d 价=%s", rc, resp.GetFinalPrice())
	}
	si := &entity.ServiceInstance{Id: 1, ProductId: e.pid, BillingType: "prepaid", BillingCycle: "monthly", CurrentPrice: "50.00",
		Specs: map[string]any{"ipn": "150", "disk": "0"}}
	st, _ := structpb.NewStruct(map[string]any{"disk": "20"})
	q, rc := Get().QuoteChange(e.ctx, app.NewContext(0), si, st)
	if rc != code.PricingSuccess {
		t.Fatalf("给已有机器加数据盘不该拒：code=%d", rc)
	}
	if !q.Price.Equal(dec("70")) {
		t.Errorf("50 + 20GB = 70，得到 %s", q.Price)
	}
}
