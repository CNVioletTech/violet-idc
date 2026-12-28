package zjmfcompat

// 下级站来问价：算不出来就回失败、说明原因，不能拿方案的基础价当报价——下级照这个价卖出去，随后来下单又会被拒。

import (
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
)

// setupQuote 基础价 100（月付、年付）；「CPU」1-64 核、每核 40 元；「独立IP」1-200 个，月付只给 1-100 配了每个 5 元。
func setupQuote(t *testing.T, tag string) (*supplierFx, string) {
	t.Helper()
	s := newSupplier(t, tag)
	month := s.f.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, s.Product)
	year := s.f.ID(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, priority, status, created_at, updated_at)
		VALUES ($1, '年付', 'prepaid', 'annually', 1000, 0, 1, NOW(), NOW()) RETURNING id`, s.Product)
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(s.f.Ctx, `DELETE FROM pricing_items WHERE plan_id = ANY($1)`, []int64{month, year})
		_, _ = globals.DB.Pool.Exec(s.f.Ctx, `DELETE FROM pricing_plans WHERE id = $1`, year)
		_, _ = globals.DB.Pool.Exec(s.f.Ctx, `DELETE FROM spec_templates WHERE product_id = $1`, s.Product)
	})
	for _, sp := range [][3]string{{"cpu", "CPU", "64"}, {"ipn", "独立IP", "200"}} {
		s.f.Exec(`INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, default_value, sort_order, status, created_at, updated_at)
			VALUES ($1, $2, $3, 'slider', '', false, 1, $4::numeric, '1', 0, 1, NOW(), NOW())`, s.Product, sp[1], sp[0], sp[2])
	}
	for plan, end := range map[int64]int{month: 101, year: 201} {
		s.f.Exec(`INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order) VALUES ($1, 'cpu', 'CPU', 'per_unit', 40, 0, 1, 0)`, plan)
		item := s.f.ID(`INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order) VALUES ($1, 'ipn', '独立IP', 'tiered', 0, 0, 1, 1) RETURNING id`, plan)
		s.f.Exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) VALUES ($1, 1, $2, 5, 0)`, item, end)
	}
	return s, s.token()
}

func (s *supplierFx) askV10(tok, cycle, cpu, ipn string) supplierResp {
	return s.call("POST", fmt.Sprintf("/console/v1/reidcsmart_common/product/%d/configoption/calculate", s.Product), tok,
		map[string]string{"config_options[cycle]": cycle, "config_options[cpu]": cpu, "config_options[ipn]": ipn, "qty": "1"})
}

func (s *supplierFx) askFinance(tok, cycle, cpu, ipn string) supplierResp {
	return s.call("POST", "/cart/get_total", tok,
		map[string]string{"pid": fmt.Sprint(s.Product), "billingcycle": cycle, "qty": "1", "configoption[cpu]": cpu, "configoption[ipn]": ipn})
}

func TestDownstreamQuoteFailsWhenUnpriced(t *testing.T) {
	s, tok := setupQuote(t, "quo")
	for _, face := range []struct {
		name  string
		month string
		year  string
		ask   func(tok, cycle, cpu, ipn string) supplierResp
		price string // 响应里报价怎么写
	}{
		{"魔方V10", "monthly", "annually", s.askV10, `"price":"%s"`},
		{"老财务", "monthly", "annually", s.askFinance, `"sale_total":"%s"`},
	} {
		t.Run(face.name, func(t *testing.T) {
			// 对照：配了价的照常报
			if r := face.ask(tok, face.month, "8", "100"); r.Status != 200 || !strings.Contains(r.Raw, fmt.Sprintf(face.price, "920.00")) {
				t.Errorf("8 核 100 个 IP 应 920.00：%s", r.Raw)
			}
			if r := face.ask(tok, face.year, "8", "150"); r.Status != 200 || !strings.Contains(r.Raw, fmt.Sprintf(face.price, "2070.00")) {
				t.Errorf("年付 8 核 150 个 IP 应 2070.00：%s", r.Raw)
			}
			// 没配价的：失败，说明是哪一项
			r := face.ask(tok, face.month, "8", "150")
			if r.Status == 200 || !strings.Contains(r.Msg, "独立IP") || !strings.Contains(r.Msg, "150") {
				t.Errorf("没配价的配置应回失败、说明是哪一项：status=%d msg=%q %s", r.Status, r.Msg, r.Raw)
			}
			// 别的算价错误（数量不是数字）：也是失败，不能报基础价
			if r := face.ask(tok, face.month, "abc", "1"); r.Status == 200 || r.Msg == "" || strings.Contains(r.Raw, "100.00") {
				t.Errorf("算不出价应回失败：status=%d msg=%q %s", r.Status, r.Msg, r.Raw)
			}
		})
	}

	// V10 问价里带的各周期价目：这套配置在月付没配价，只列年付
	r := s.askV10(tok, "annually", "8", "150")
	if !strings.Contains(r.Raw, `"id":"annually"`) || strings.Contains(r.Raw, `"id":"monthly"`) {
		t.Errorf("各周期价目不该列算不出价的月付：%s", r.Raw)
	}
	if r := s.askV10(tok, "annually", "8", "100"); !strings.Contains(r.Raw, `"id":"annually"`) || !strings.Contains(r.Raw, `"id":"monthly"`) {
		t.Errorf("两个周期都配了价的都要列：%s", r.Raw)
	}
}

// 商品详情、列表、订购页：某个周期算不出价时不报基础价；都算得出时和原来一样。
func TestDownstreamCatalogSkipsUnpriceableCycles(t *testing.T) {
	s, tok := setupQuote(t, "quc")
	detail := fmt.Sprintf("/api/v1/product/%d", s.Product)
	fin := fmt.Sprintf("/api/product/%d", s.Product)
	setCfg := func() supplierResp {
		return s.call("POST", "/cart/set_config", tok, map[string]string{"pid": fmt.Sprint(s.Product), "billingcycle": "monthly"})
	}
	for _, path := range []string{detail, fin} {
		if r := s.call("GET", path, tok, nil); r.Status != 200 || !strings.Contains(r.Raw, `"price":"100.00"`) {
			t.Errorf("%s 应照常报 100.00：%s", path, r.Raw)
		}
	}
	if r := setCfg(); !strings.Contains(r.Raw, `"billingcycle":"monthly"`) || !strings.Contains(r.Raw, `"billingcycle":"annually"`) {
		t.Errorf("两个周期都要列：%s", r.Raw)
	}
	// 第一张方案的周期写成计价引擎不认的老写法：列得出来、算不出价，下单也会被拒
	s.f.Exec(`UPDATE pricing_plans SET billing_cycle = 'semiannually' WHERE product_id = $1 AND billing_cycle = 'monthly'`, s.Product)
	if r := s.call("GET", detail, tok, nil); r.Status != 200 || !strings.Contains(r.Raw, `"price":"1000.00"`) || !strings.Contains(r.Raw, `"cycle_key":"annually"`) {
		t.Errorf("第一个周期算不出价，应报年付的 1000.00：%s", r.Raw)
	}
	if r := setCfg(); strings.Contains(r.Raw, `"billingcycle":"semiannually"`) || !strings.Contains(r.Raw, `"billingcycle":"annually"`) {
		t.Errorf("算不出价的半年付不该列：%s", r.Raw)
	}
	s.f.Exec(`UPDATE pricing_plans SET status = 2 WHERE product_id = $1 AND billing_cycle = 'annually'`, s.Product)
	if r := s.call("GET", detail, tok, nil); r.Status == 200 || r.Msg == "" {
		t.Errorf("一个周期都算不出价，应回失败：%s", r.Raw)
	}
	// 老财务的商品接口不带身份，报的是标价，不是代理价：照旧
	if r := s.call("GET", fin, tok, nil); r.Status != 200 || !strings.Contains(r.Raw, `"price":"100.00"`) {
		t.Errorf("老财务商品接口照旧报标价：%s", r.Raw)
	}
}

// 续费价目：迁移来的机器规格认不出来（算不出价），机器自己的周期照现价列，下级才续得了。
func TestDownstreamRenewPageListsOwnCycle(t *testing.T) {
	s, tok := setupQuote(t, "qur")
	order, si := s.host(1, "active", "{}")
	v10 := func() string { return s.call("GET", fmt.Sprintf("/console/v1/host/%d/renew", order), tok, nil).Raw }
	fin := func() string {
		return s.call("GET", "/host/renewpage", tok, map[string]string{"hostid": fmt.Sprint(order)}).Raw
	}
	s.f.Exec(`UPDATE service_instances SET specs = '{"cpu":"2","ipn":"1"}'::jsonb, current_price = 77 WHERE id = $1`, si)
	if r := v10(); !strings.Contains(r, `"price":"185.00"`) || !strings.Contains(r, `"price":"1085.00"`) {
		t.Errorf("算得出的照旧：%s", r)
	}
	s.f.Exec(`UPDATE service_instances SET specs = '{"cpu":"2核","ipn":"1"}'::jsonb WHERE id = $1`, si)
	if r := v10(); !strings.Contains(r, `"price":"77.00"`) || strings.Contains(r, `"price":"100.00"`) || strings.Contains(r, `"price":"1000.00"`) {
		t.Errorf("机器自己的周期应列现价 77，别的周期不列：%s", r)
	}
	if r := fin(); !strings.Contains(r, `"amount":"77.00"`) || strings.Contains(r, `"amount":"100.00"`) || strings.Contains(r, `"amount":"1000.00"`) {
		t.Errorf("老财务续费页同上：%s", r)
	}
}

// 规格认不出来的老机器：周期写成老写法的也要列出自己的周期；方案另配了续费价的按续费价列，和真续费收的一样。
func TestDownstreamRenewPageOldCycleAndRenewalPrice(t *testing.T) {
	s, tok := setupQuote(t, "quy")
	hid, si := s.host(1, "active", "{}")
	page := func() string { return s.call("GET", fmt.Sprintf("/console/v1/host/%d/renew", hid), tok, nil).Raw }
	fin := func() string {
		return s.call("GET", "/host/renewpage", tok, map[string]string{"hostid": fmt.Sprint(hid)}).Raw
	}
	s.f.Exec(`UPDATE pricing_plans SET renewal_price = 66 WHERE product_id = $1 AND billing_cycle = 'monthly'`, s.Product)
	s.f.Exec(`UPDATE service_instances SET specs = '{"cpu":"2核","ipn":"1"}'::jsonb, current_price = 77, billing_cycle = 'monthly' WHERE id = $1`, si)
	real := s.call("POST", fmt.Sprintf("/console/v1/host/%d/renew", hid), tok, map[string]string{"billing_cycle": ""})
	if fmt.Sprint(real.Data["amount"]) != "66.00" {
		t.Fatalf("真续费应收续费价 66：%s", real.Raw)
	}
	if r := page(); !strings.Contains(r, `"price":"66.00"`) {
		t.Errorf("续费页应和真续费一样报 66：%s", r)
	}
	if r := fin(); !strings.Contains(r, `"amount":"66.00"`) {
		t.Errorf("老财务续费页应报 66：%s", r)
	}
	s.f.Exec(`UPDATE pricing_plans SET renewal_price = NULL WHERE product_id = $1`, s.Product)
	s.f.Exec(`UPDATE pricing_plans SET billing_cycle = 'semi_annually' WHERE product_id = $1 AND billing_cycle = 'annually'`, s.Product)
	for _, cy := range []string{"semi_annually", "semiannually", "half_yearly", "6m"} {
		s.f.Exec(`UPDATE service_instances SET billing_cycle = $2 WHERE id = $1`, si, cy)
		if r := page(); !strings.Contains(r, `"cycle":"semi_annually"`) || !strings.Contains(r, `"price":"77.00"`) {
			t.Errorf("周期写成 %s：应列出半年付、按现价 77：%s", cy, r)
		}
		if r := fin(); !strings.Contains(r, `"amount":"77.00"`) {
			t.Errorf("周期写成 %s，老财务续费页：%s", cy, r)
		}
	}
}

// 默认配置没配价的商品：订购页仍要列出周期（下游一打开就取第一个），价按头一个配了价的取值算；真拿没配价的来问照旧失败。
func TestDownstreamOrderPageKeepsCyclesWhenDefaultUnpriced(t *testing.T) {
	s, tok := setupQuote(t, "qud")
	s.f.Exec(`UPDATE spec_templates SET default_value = '150' WHERE product_id = $1 AND code = 'ipn'`, s.Product)
	r := s.call("GET", fmt.Sprintf("/console/v1/reidcsmart_common/product/%d/configoption", s.Product), tok, nil).Raw
	// 月付只配到 100 个：按 1 个算 100+40+5；年付配到 200 个：按默认的 150 个算 1000+40+750
	if !strings.Contains(r, `"cycle_amount":"145.00"`) || !strings.Contains(r, `"cycle_amount":"1790.00"`) {
		t.Errorf("订购页应列出月付 145、年付 1790：%s", r)
	}
	if q := s.askV10(tok, "monthly", "1", "150"); q.Status == 200 {
		t.Errorf("150 个没配价，问价要失败：%s", q.Raw)
	}
	if q := s.askV10(tok, "monthly", "1", "10"); q.Status != 200 || strings.Count(q.Raw, `"cycle_amount"`) != 2 {
		t.Errorf("换成 10 个能买：%s", q.Raw)
	}
}
