package order_service_test

// pay-01 / pay-02：规格先统一成规范写法，再计价、落快照、开通，几处用同一份值；
// 要收费的规格没提交时补上默认值再计价，补不了的拒单。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
)

var bigServer = map[string]any{"cpu": float64(64), "memory_gb": float64(256), "disk_gb": float64(2000)} // 10+640+1280+2000

// 同一套配置换着写法提交：认得出的一律按规范值计价和落快照，认不出的拒掉。
func TestSpecSpelling_Order(t *testing.T) {
	s := newShop(t, "spell")
	pid := s.server("10")
	for _, c := range []struct {
		name  string
		specs map[string]any
		want  int
	}{
		{"正常数字", bigServer, code.OrderSuccess},
		{"正常字符串", map[string]any{"cpu": "64", "memory_gb": "256", "disk_gb": "2000"}, code.OrderSuccess},
		{"八位小数的零", map[string]any{"cpu": "64.00000000", "memory_gb": "256.00000000", "disk_gb": "2000.00000000"}, code.OrderSuccess},
		{"数字带很小的尾数", map[string]any{"cpu": 64.000000001, "memory_gb": 256.000000001, "disk_gb": 2000.000000001}, code.OrderSuccess},
		{"数字略小一点", map[string]any{"cpu": 63.9999999999, "memory_gb": 255.9999999999, "disk_gb": 1999.9999999999}, code.OrderSuccess},
		{"九个零的字符串", map[string]any{"cpu": "64.000000000", "memory_gb": "256.000000000", "disk_gb": "2000.000000000"}, code.OrderSuccess},
		{"科学计数法", map[string]any{"cpu": "6.4e1", "memory_gb": "2.56e2", "disk_gb": "2e3"}, code.OrderSuccess},
		{"十六进制浮点", map[string]any{"cpu": "0x1p6", "memory_gb": "0x1p8", "disk_gb": "2000"}, code.OrderSuccess},
		{"前后有空白", map[string]any{"cpu": strings.Repeat(" ", 80) + "64", "memory_gb": "256" + strings.Repeat(" ", 80), "disk_gb": " 2000 "}, code.OrderSuccess},
		{"超过上限", map[string]any{"cpu": float64(65), "memory_gb": float64(256), "disk_gb": float64(2000)}, code.InvalidSpecs},
		{"不在刻度上", map[string]any{"cpu": 63.5, "memory_gb": float64(256), "disk_gb": float64(2000)}, code.InvalidSpecs},
		{"不是数字", map[string]any{"cpu": "sixty-four", "memory_gb": float64(256), "disk_gb": float64(2000)}, code.InvalidSpecs},
		{"无穷大", map[string]any{"cpu": "Inf", "memory_gb": float64(256), "disk_gb": float64(2000)}, code.InvalidSpecs},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := s.on(t)
			oid, got, rc := s.order(pid, c.specs, 1)
			if rc != c.want {
				t.Fatalf("code=%d，应为 %d", rc, c.want)
			}
			if rc != code.OrderSuccess {
				return
			}
			if got != "3930.00" {
				t.Errorf("应付 %s，应为 3930.00", got)
			}
			for k, want := range map[string]string{"cpu": "64", "memory_gb": "256", "disk_gb": "2000"} {
				if v := s.snapshot(oid, k); v != want {
					t.Errorf("快照 %s = %q，应为 %q", k, v, want)
				}
			}
		})
	}
}

// 付款开通后，实例上的规格和单价就是计价用的那一份。
func TestSpecSpelling_Provisioned(t *testing.T) {
	s := newShop(t, "spellpv")
	si := s.buy(s.server("10"), map[string]any{"cpu": 64.000000001, "memory_gb": 256.000000001, "disk_gb": 2000.000000001}, 1)
	st := s.state(si)
	if st.Price != "3930.00" || s.spec(si, "cpu") != "64" || s.spec(si, "disk_gb") != "2000" {
		t.Errorf("单价 %s 规格 %s", st.Price, st.Specs)
	}
}

// 购物车列表、结算与直接下单同价；升配、升配预览、降配也用规范值。
func TestSpecSpelling_OtherEntries(t *testing.T) {
	s := newShop(t, "spellmore")
	pid := s.server("10")
	odd := map[string]any{"cpu": 64.000000001, "memory_gb": 256.000000001, "disk_gb": 2000.000000001}

	t.Run("购物车", func(t *testing.T) {
		s := s.on(t)
		c := s.Req(s.uid, s.tid)
		if rc := cart_service.Get().Add(s.Ctx, c, &cart_service.AddReq{ProductId: pid, Quantity: 1, BillingType: 1, BillingCycle: 1, Specs: odd}); rc != code.CartSuccess {
			t.Fatalf("加购 code=%d", rc)
		}
		list, rc := cart_service.Get().List(s.Ctx, c)
		if rc != code.CartSuccess {
			t.Fatalf("列表 code=%d", rc)
		}
		if l := list["list"].([]cart_service.CartLine); len(l) != 1 || l[0].Amount != "3930.00" {
			t.Errorf("购物车列表金额不对：%+v", l)
		}
		if _, rc := cart_service.Get().Checkout(s.Ctx, c, &cart_service.CheckoutReq{}); rc != code.CartSuccess {
			t.Fatalf("结算 code=%d", rc)
		}
		oid := s.ID(`SELECT id FROM orders WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, s.tid)
		var amt string
		_ = globals.DB.Pool.QueryRow(s.Ctx, `SELECT payable_amount::numeric(20,2)::text FROM orders WHERE id = $1`, oid).Scan(&amt)
		if amt != "3930.00" || s.snapshot(oid, "cpu") != "64" {
			t.Errorf("结算应付 %s，快照 cpu=%s", amt, s.snapshot(oid, "cpu"))
		}
	})
	t.Run("试算", func(t *testing.T) {
		s := s.on(t)
		for _, sp := range []map[string]any{bigServer, odd} {
			resp, rc := pricing_service.Get().CalculatePrice(s.Ctx, s.Req(s.uid, s.tid), &pricing.CalculatePriceReq{ProductId: pid, Specs: specsOf(sp), BillingType: 1, BillingCycle: p32(1)})
			if rc != code.PricingSuccess || resp.FinalPrice != "3930.00" {
				t.Errorf("%v：code=%d 价格 %s", sp, rc, resp.FinalPrice)
			}
		}
		if resp, rc := pricing_service.Get().CalculatePrice(s.Ctx, s.Req(s.uid, s.tid), &pricing.CalculatePriceReq{ProductId: pid,
			Specs: specsOf(map[string]any{"cpu": "sixty-four", "memory_gb": "1", "disk_gb": "20"}), BillingType: 1, BillingCycle: p32(1)}); rc != code.InvalidSpecs {
			t.Errorf("认不出的数量应拒：code=%d 价格 %s", rc, resp.FinalPrice)
		}
	})
	t.Run("升配", func(t *testing.T) {
		s := s.on(t)
		si := s.buy(pid, smallServer, 1)
		_, want, rc := s.upgradeOrder(si, map[string]any{"cpu": float64(5), "disk_gb": float64(2000)})
		if rc != code.Success {
			t.Fatalf("code=%d", rc)
		}
		sp := map[string]any{"cpu": float64(5), "memory_gb": float64(4), "disk_gb": 2000.000000001}
		pv, rc := pricing_service.Get().UpgradePreview(s.Ctx, s.Req(s.uid, s.tid), &pricing.UpgradePreviewReq{ServiceInstanceId: si, NewSpecs: specsOf(sp)})
		if rc != code.PricingSuccess {
			t.Fatalf("预览 code=%d", rc)
		}
		near(t, "预览差价", pv.Difference, want, "0.05")
		oid, got, rc := s.upgradeOrder(si, sp)
		if rc != code.Success {
			t.Fatalf("code=%d", rc)
		}
		near(t, "升配差价", got, want, "0.05")
		s.mustPay(oid)
		if st := s.state(si); st.Price != "2080.00" || s.spec(si, "disk_gb") != "2000" { // 10+50+20+2000
			t.Errorf("升配后单价 %s 规格 %s", st.Price, st.Specs)
		}
	})
	t.Run("降配", func(t *testing.T) {
		s := s.on(t)
		si := s.buy(pid, bigServer, 1)
		s.downgrade(si, map[string]any{"disk_gb": 1000.000000001})
		var price, disk string
		_ = globals.DB.Pool.QueryRow(s.Ctx, `SELECT extra->>'pending_price', extra->'pending_specs'->>'disk_gb' FROM service_instances WHERE id = $1`, si).Scan(&price, &disk)
		if price != "2930.00" || disk != "1000" {
			t.Errorf("待生效单价 %s、磁盘 %s", price, disk)
		}
	})
}

// 商品里真有小数的配置（0.5 核）要原样保留；没有规格模板、只有计价项的规格同样严格认数。
func TestSpecSpelling_KeepsRealDecimals(t *testing.T) {
	s := newShop(t, "spelldec")
	pid := s.Product("manual", nil, "1")
	plan := s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid)
	s.SelectSpec(pid, "cpu", "0.5", "1", "2.0")
	s.Exec(`INSERT INTO spec_templates (product_id, name, code, input_type, required, min_value, max_value, step, default_value, sort_order, status)
		VALUES ($1, 'mem', 'mem', 'slider', false, 0.5, 8, 0.5, '1', 1, 1), ($1, 'cap', 'cap', 'input', false, 0.25, 9, 1, '1.25', 2, 1)`, pid)
	s.priceItem(plan, "cpu", "per_unit", "10")
	s.priceItem(plan, "mem", "per_unit", "4")
	s.priceItem(plan, "cap", "per_unit", "100")
	s.priceItem(plan, "ip_num", "per_unit", "3") // 没有规格模板：不带的按最少 1 个收
	for _, c := range []struct {
		name  string
		specs map[string]any
		amt   string
		snap  map[string]string
		rc    int
	}{
		{"小数档位与小数步长", map[string]any{"cpu": "0.5", "mem": 1.5, "cap": 2.25}, "240.00", map[string]string{"cpu": "0.5", "mem": "1.5", "cap": "2.25"}, code.OrderSuccess},
		{"带尾数的小数", map[string]any{"cpu": 0.5, "mem": 1.5000000001, "cap": "2.2500000000001"}, "240.00", map[string]string{"cpu": "0.5", "mem": "1.5", "cap": "2.25"}, code.OrderSuccess},
		{"选项按站长填的写法落快照", map[string]any{"cpu": float64(2), "mem": 1, "cap": 1.25}, "153.00", map[string]string{"cpu": "2.0"}, code.OrderSuccess},
		{"只有计价项的规格", map[string]any{"cpu": "1", "mem": 1, "cap": 1.25, "ip_num": 5.000000000001}, "155.00", map[string]string{"ip_num": "5"}, code.OrderSuccess},
		{"只有计价项的规格_认不出", map[string]any{"cpu": "1", "mem": 1, "cap": 1.25, "ip_num": "five"}, "", nil, code.InvalidSpecs},
		{"只有计价项的规格_负数", map[string]any{"cpu": "1", "mem": 1, "cap": 1.25, "ip_num": float64(-5)}, "", nil, code.InvalidSpecs},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := s.on(t)
			for k, v := range c.specs {
				if n, ok := v.(int); ok {
					c.specs[k] = float64(n)
				}
			}
			oid, amt, rc := s.order(pid, c.specs, 1)
			if rc != c.rc || amt != c.amt {
				t.Fatalf("code=%d 应付 %q，应为 %d / %q", rc, amt, c.rc, c.amt)
			}
			for k, want := range c.snap {
				if v := s.snapshot(oid, k); v != want {
					t.Errorf("快照 %s = %q，应为 %q", k, v, want)
				}
			}
		})
	}
}

// 按选项加价的系数：数字写法提交也要算到（1000000 这种大数以前会对不上）。
func TestSpecSpelling_PriceFactor(t *testing.T) {
	s := newShop(t, "spellfac")
	pid := s.Product("manual", nil, "10")
	s.SelectSpec(pid, "edition", "1", "1000000")
	s.SelectSpec(pid, "zone_tag", "a")
	s.priceItem(s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid), "zone_tag", "fixed", "0")
	s.Exec(`UPDATE spec_options SET price_factor = 3 WHERE value = '1000000' AND template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, pid)
	for _, v := range []any{"1000000", float64(1000000), "1e6", "1000000.0"} {
		if _, amt, rc := s.order(pid, map[string]any{"edition": v}, 1); rc != code.OrderSuccess || amt != "30.00" {
			t.Errorf("%v：code=%d 应付 %s，应为 30.00", v, rc, amt)
		}
	}
	if _, amt, rc := s.order(pid, map[string]any{"edition": "1"}, 1); rc != code.OrderSuccess || amt != "10.00" {
		t.Errorf("对照：code=%d 应付 %s", rc, amt)
	}
}

// 要收费的规格没提交：有默认值按默认值计价并落快照；必填又没有默认值的拒单，说清楚缺哪项。
func TestMissingPaidSpec(t *testing.T) {
	s := newShop(t, "missing")

	t.Run("滑块带默认值", func(t *testing.T) {
		s := s.on(t)
		pid := s.server("10")
		oid, amt, rc := s.order(pid, map[string]any{}, 1) // 默认 2 核 4G 20G
		if rc != code.OrderSuccess || amt != "70.00" || s.snapshot(oid, "cpu") != "2" || s.snapshot(oid, "disk_gb") != "20" {
			t.Errorf("整个不带：code=%d 应付 %s", rc, amt)
		}
		if _, amt, rc = s.order(pid, map[string]any{"cpu": float64(4)}, 1); rc != code.OrderSuccess || amt != "90.00" {
			t.Errorf("只带 CPU：code=%d 应付 %s，应为 90.00", rc, amt)
		}
		resp, rc := pricing_service.Get().PurchaseQuote(s.Ctx, s.Req(s.uid, s.tid), &pricing.CalculatePriceReq{ProductId: pid, Specs: specsOf(map[string]any{"cpu": float64(4)}), BillingType: 1, BillingCycle: p32(1)})
		if rc != code.PricingSuccess || resp.FinalPrice != "90.00" {
			t.Errorf("选购试算应与下单同价：code=%d %s", rc, resp.FinalPrice)
		}
	})
	t.Run("必填没有默认值", func(t *testing.T) {
		s := s.on(t)
		pid := s.Product("manual", nil, "0")
		s.SelectSpec(pid, "cpu", "1", "4")
		s.Exec(`UPDATE spec_templates SET required = true WHERE product_id = $1`, pid)
		s.priceItem(s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid), "cpu", "per_unit", "10")
		if _, amt, rc := s.order(pid, map[string]any{"cpu": "4"}, 1); rc != code.OrderSuccess || amt != "40.00" {
			t.Errorf("对照 选 4 核：code=%d 应付 %s", rc, amt)
		}
		ctx := errdetail.With(s.Ctx)
		_, rc := order_service.Get().CreateOrder(ctx, s.Req(s.uid, s.tid), &order.CreateOrderReq{ProductId: pid, Specs: specsOf(map[string]any{}), BillingType: 1, BillingCycle: p32(1)})
		if rc != code.InvalidSpecs || errdetail.Get(ctx) != "请选择 cpu" {
			t.Errorf("整个不带应拒：code=%d detail=%q", rc, errdetail.Get(ctx))
		}
	})
	t.Run("选填没有默认值_按选购页的第一项", func(t *testing.T) {
		s := s.on(t)
		pid := s.Product("manual", nil, "5")
		s.SelectSpec(pid, "cpu", "2", "4")
		s.priceItem(s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid), "cpu", "per_unit", "10")
		if oid, amt, rc := s.order(pid, map[string]any{}, 1); rc != code.OrderSuccess || amt != "25.00" || s.snapshot(oid, "cpu") != "2" {
			t.Errorf("code=%d 应付 %s", rc, amt)
		}
	})
	t.Run("按条件显示的规格", func(t *testing.T) {
		s := s.on(t)
		pid := s.Product("manual", nil, "0")
		plan := s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid)
		s.SelectSpec(pid, "line_id", "1", "2")
		s.SelectSpec(pid, "bw", "100")
		s.SelectSpec(pid, "bw_l2", "10")
		s.Exec(`UPDATE spec_templates SET depends_on = '{"line_id":"1"}' WHERE product_id = $1 AND code = 'bw'`, pid)
		s.Exec(`UPDATE spec_templates SET depends_on = '{"line_id":"2"}', required = true WHERE product_id = $1 AND code = 'bw_l2'`, pid)
		s.priceItem(plan, "bw", "per_unit", "1")
		s.priceItem(plan, "bw_l2", "per_unit", "50")
		// 没显示的带宽档不算漏交
		if oid, amt, rc := s.order(pid, map[string]any{"line_id": "1", "bw": "100"}, 1); rc != code.OrderSuccess || amt != "100.00" || s.snapshot(oid, "bw_l2") != "" {
			t.Errorf("线路 1：code=%d 应付 %s", rc, amt)
		}
		// 线路没带时先补线路，再补它名下要收费的带宽，不能因为条件不满足就都不收
		if oid, amt, rc := s.order(pid, map[string]any{}, 1); rc != code.OrderSuccess || amt != "100.00" || s.snapshot(oid, "line_id") != "1" || s.snapshot(oid, "bw") != "100" {
			t.Errorf("整个不带：code=%d 应付 %s", rc, amt)
		}
		if _, _, rc := s.order(pid, map[string]any{"line_id": "2"}, 1); rc != code.InvalidSpecs {
			t.Errorf("线路 2 必填的带宽没带应拒：code=%d", rc)
		}
	})
	t.Run("按选项加价的规格", func(t *testing.T) {
		s := s.on(t)
		pid := s.Product("manual", nil, "10")
		s.SelectSpec(pid, "edition", "pro", "lite")
		s.SelectSpec(pid, "zone_tag", "a")
		s.priceItem(s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid), "zone_tag", "fixed", "0")
		s.Exec(`UPDATE spec_options SET price_factor = 3 WHERE value = 'pro' AND template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, pid)
		if _, amt, rc := s.order(pid, map[string]any{}, 1); rc != code.OrderSuccess || amt != "30.00" {
			t.Errorf("code=%d 应付 %s，应为 30.00", rc, amt)
		}
	})
	t.Run("不收费的选填规格不补也不拦", func(t *testing.T) {
		s := s.on(t)
		pid := s.Product("manual", nil, "10")
		s.SelectSpec(pid, "note", "a", "b")
		if oid, amt, rc := s.order(pid, map[string]any{}, 1); rc != code.OrderSuccess || amt != "10.00" || s.snapshot(oid, "note") != "" {
			t.Errorf("code=%d 应付 %s 快照 note=%q", rc, amt, s.snapshot(oid, "note"))
		}
	})
	t.Run("购物车结算同样补", func(t *testing.T) {
		s := s.on(t)
		pid := s.server("10")
		c := s.Req(s.uid, s.tid)
		if rc := cart_service.Get().Add(s.Ctx, c, &cart_service.AddReq{ProductId: pid, Quantity: 1, BillingType: 1, BillingCycle: 1, Specs: map[string]any{}}); rc != code.CartSuccess {
			t.Fatalf("加购 code=%d", rc)
		}
		list, _ := cart_service.Get().List(s.Ctx, c)
		if l := list["list"].([]cart_service.CartLine); len(l) != 1 || l[0].Amount != "70.00" {
			t.Errorf("购物车列表：%+v", l)
		}
		if _, rc := cart_service.Get().Checkout(s.Ctx, c, &cart_service.CheckoutReq{}); rc != code.CartSuccess {
			t.Fatalf("结算 code=%d", rc)
		}
		oid := s.ID(`SELECT id FROM orders WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, s.tid)
		if s.snapshot(oid, "cpu") != "2" {
			t.Errorf("结算快照没补默认值")
		}
	})
}

var smallServer = map[string]any{"cpu": float64(2), "memory_gb": float64(4), "disk_gb": float64(20)} // 10+20+20+20 = 70
