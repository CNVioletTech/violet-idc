package order_service

// 验收 4：「仅代理商」的线路，普通客户看不见也买不了；代理商能看能买。「仅会员」反过来。
// 看不到的线路下单回 73131（和不属于这个商品的线路一样，安全检查低危 1），不是 73134。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestRouteVisibility(t *testing.T) {
	f := routefix.New(t)
	cu, ct := f.Tenant("customer")
	ru, rt := f.Tenant("reseller")
	f.Reseller(rt)
	region := f.Region("北京")
	zone := f.Zone(region, "北京一区", 0)
	agentOnly := f.Route(zone, "代理专线", nil)
	memberOnly := f.Route(zone, "会员专线", nil)
	open := f.Route(zone, "普通线路", nil)
	vis := func(id int64, v int16) {
		if fl := route_service.Update(f.Ctx, id, route_service.Input{Visibility: &v}); fl != nil {
			t.Fatal(fl)
		}
	}
	vis(agentOnly, 2)
	vis(memberOnly, 1)
	p := f.Product("manual", nil, "8.00")
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{agentOnly, memberOnly, open}}); fl != nil {
		t.Fatal(fl)
	}
	names := func(tid int64, logged bool) []int64 {
		pl, _ := route_service.ProductPlacements(f.Ctx, p, route_policy.Viewer{TenantID: tid, LoggedIn: logged}, 1)
		var out []int64
		for _, r := range pl.Regions[0].Zones[0].Routes {
			out = append(out, r.ID)
		}
		return out
	}
	if got := names(ct, true); len(got) != 2 || got[0] != memberOnly || got[1] != open {
		t.Fatalf("普通客户应只看到会员专线和普通线路: %v", got)
	}
	if got := names(rt, true); len(got) != 2 || got[0] != agentOnly || got[1] != open {
		t.Fatalf("代理商应只看到代理专线和普通线路: %v", got)
	}
	if got := names(0, false); len(got) != 1 || got[0] != open {
		t.Fatalf("访客应只看到普通线路: %v", got)
	}
	specs, _ := structpb.NewStruct(map[string]any{})
	buy := func(uid, tid, route int64) int {
		_, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: p, RouteId: i64(route), Specs: specs,
			BillingType: 1, BillingCycle: i32(1)})
		return rc
	}
	if rc := buy(cu, ct, agentOnly); rc != code.RouteNotForProduct {
		t.Fatalf("普通客户买仅代理商线路应拒 73131，得到 %d", rc)
	}
	if rc := buy(ru, rt, agentOnly); rc != code.OrderSuccess {
		t.Fatalf("代理商买仅代理商线路应成功，得到 %d", rc)
	}
	if rc := buy(ru, rt, memberOnly); rc != code.RouteNotForProduct {
		t.Fatalf("代理商买仅会员线路应拒 73131，得到 %d", rc)
	}
	if rc := buy(cu, ct, memberOnly); rc != code.OrderSuccess {
		t.Fatalf("本站客户买仅会员线路应成功，得到 %d", rc)
	}
}
