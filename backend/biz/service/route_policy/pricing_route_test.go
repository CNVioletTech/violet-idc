package route_policy_test

// 安全检查（第三步一期）低危 3：价格试算（POST /api/v1/pricing/calculate，访客可调；开放接口 /api/open/v1/pricing/calculate
// 也是它）带 route_id 时，按调用方身份走和客户自己下单同一个线路判定：
//   - 看不到的线路（仅代理商、仅会员、不属于这个商品）一律 73131，不给价，也分不出「这个商品勾没勾这条线路」、停没停用；
//   - 看得到的线路停用、停止新购、可用区暂不能买：和下单一样拦（73132 / 73133 / 73135）；
//   - 通过的照旧把线路的上游参数注入同名规格再算（只影响按线路拆开的规格档）；不带 route_id 的试算不受影响。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestPricingWithRouteFollowsOrderRules(t *testing.T) {
	h := newHiddenFixture(t)
	f := h.f
	uid, tid := f.Tenant("sfprice")
	// 方案上挂一个 line_id 的 0 元计价项：试算明细里能看到注入后的 line_id，价格不变
	f.Exec(`INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price)
		SELECT id, 'line_id', '线路', 'fixed', 0 FROM pricing_plans WHERE product_id = $1`, h.product)

	anon := app.NewContext(0) // 访客：没有用户令牌、没有租户
	plain := f.Req(uid, tid)  // 已登录的普通客户（不是代理商）
	viewers := []struct {
		name string
		c    *app.RequestContext
	}{{"访客", anon}, {"普通客户", plain}}
	one := int32(1)
	calc := func(c *app.RequestContext, rid *int64) (*pricing.CalculatePriceResp, int) {
		return pricing_service.Get().CalculatePrice(f.Ctx, c, &pricing.CalculatePriceReq{ProductId: h.product, RouteId: rid,
			BillingType: 1, BillingCycle: &one})
	}
	lineOf := func(resp *pricing.CalculatePriceResp) string {
		for _, d := range resp.GetDetails() {
			if d.GetSpecCode() == "line_id" {
				return d.GetQuantity()
			}
		}
		return ""
	}
	expectBlocked := func(what string, resp *pricing.CalculatePriceResp, rc, want int) {
		t.Helper()
		t.Logf("%s：rc=%d price=%s", what, rc, resp.GetFinalPrice())
		if rc != want {
			t.Errorf("%s：应回 %d，得到 %d（price=%s）", what, want, rc, resp.GetFinalPrice())
		}
		if resp.GetFinalPrice() != "0.00" || len(resp.GetDetails()) != 0 {
			t.Errorf("%s：不通过时不该带价格，得到 price=%s details=%v", what, resp.GetFinalPrice(), resp.GetDetails())
		}
	}

	// 1) 不带 route_id：和改造前一样照算
	for _, v := range viewers {
		if resp, rc := calc(v.c, nil); rc != code.PricingSuccess || resp.GetFinalPrice() != "10.00" {
			t.Fatalf("%s 不带 route_id 试算应照常算出 10.00，得到 rc=%d price=%s", v.name, rc, resp.GetFinalPrice())
		}
	}
	// 2) 看得到的线路：照算，line_id 注入成这条线路的值
	for _, v := range viewers {
		resp, rc := calc(v.c, &h.open)
		if rc != code.PricingSuccess || resp.GetFinalPrice() != "10.00" || lineOf(resp) != "58" {
			t.Fatalf("%s 带看得到的线路试算应照常算出 10.00 并注入 line_id=58，得到 rc=%d price=%s line_id=%q",
				v.name, rc, resp.GetFinalPrice(), lineOf(resp))
		}
	}
	// 3) 看不到的线路（仅代理商）不管停没停用、关没关新购，和不属于这个商品的线路一样：73131、不给价
	for _, st := range hiddenStates {
		h.set(st.status, st.allowNew)
		for _, v := range viewers {
			resp, rc := calc(v.c, &h.hidden)
			expectBlocked(v.name+" · 仅代理商线路"+st.name, resp, rc, code.RouteNotForProduct)
			resp, rc = calc(v.c, &h.other)
			expectBlocked(v.name+" · 不属于这个商品的线路（对照）", resp, rc, code.RouteNotForProduct)
		}
	}
	h.set(1, true)

	// 4) 仅会员：访客看不到；本站直接注册的客户看得到（社区版没有会员，库里留着的「仅会员」谁都看不到）
	f.Exec(`UPDATE routes SET visibility = 1 WHERE id = $1`, h.open)
	resp, rc := calc(anon, &h.open)
	expectBlocked("访客 · 仅会员线路", resp, rc, code.RouteNotForProduct)
	resp, rc = calc(plain, &h.open)
	if edition.RouteHas(edition.RouteVisibilityMember) {
		if rc != code.PricingSuccess || lineOf(resp) != "58" {
			t.Fatalf("本站客户带仅会员线路试算应照常算，得到 rc=%d line_id=%q", rc, lineOf(resp))
		}
	} else {
		expectBlocked("普通客户 · 仅会员线路（社区版）", resp, rc, code.RouteNotForProduct)
	}
	f.Exec(`UPDATE routes SET visibility = 0 WHERE id = $1`, h.open)

	// 5) 看得到的线路停用、停止新购、可用区售罄：和客户自己下单同一个口径
	cases := []struct {
		name, set, reset string
		want             int
	}{
		{"停用", `UPDATE routes SET status = 2 WHERE id = $1`, `UPDATE routes SET status = 1 WHERE id = $1`, code.RouteUnavailable},
		{"停止新购", `UPDATE routes SET allow_new = false WHERE id = $1`, `UPDATE routes SET allow_new = true WHERE id = $1`, code.RouteNewDisabled},
		{"可用区售罄", `UPDATE zone_settings SET storefront_status = 'sold_out' WHERE zone_id = (SELECT zone_id FROM routes WHERE id = $1)`,
			`UPDATE zone_settings SET storefront_status = 'visible' WHERE zone_id = (SELECT zone_id FROM routes WHERE id = $1)`, code.RouteZoneUnavailable},
	}
	for _, cs := range cases {
		f.Exec(cs.set, h.open)
		for _, v := range viewers {
			resp, rc := calc(v.c, &h.open)
			expectBlocked(v.name+" · 看得到的线路"+cs.name, resp, rc, cs.want)
		}
		f.Exec(cs.reset, h.open)
	}
	if resp, rc := calc(plain, &h.open); rc != code.PricingSuccess || lineOf(resp) != "58" {
		t.Fatalf("恢复后应照常算，得到 rc=%d line_id=%q", rc, lineOf(resp))
	}
}
