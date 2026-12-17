package service_instance_service

// 复查建议修第 1 条的原始场景（商业版：可见范围「仅代理商」）：
// 没归线路的老实例不能经升级把 line_id 改到「仅代理商」的线路上；代理商自己可以。
// 看不到的目标线路回 73131、不带线路名（和新购同一个口径，安全检查低危 1），不是 73134。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestUnassignedInstanceCannotReachResellerOnlyRoute(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("plain")
	auid, atid := f.Tenant("agent")
	f.Reseller(atid)
	zone := f.Zone(f.Region("华北"), "天津一区", 0)
	p := f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id"}`}, "10.00")
	f.SelectSpec(p, "line_id", "58", "59")
	r58 := f.Route(zone, "普通", map[string]string{"line_id": "58"})
	r59 := f.Route(zone, "代理专线", map[string]string{"line_id": "59"})
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r58, r59}}); fl != nil {
		t.Fatal(fl)
	}
	vis := int16(2)
	if fl := route_service.Update(f.Ctx, r59, route_service.Input{Visibility: &vis}); fl != nil {
		t.Fatal(fl)
	}
	to59, _ := structpb.NewStruct(map[string]any{"line_id": "59"})
	old := instanceOn(f, tid, p, 0, 0, `{"line_id":"58"}`)
	if _, rc := Get().UpgradeServiceInstance(f.Ctx, f.Req(uid, tid), &service_instance.UpgradeServiceInstanceReq{Id: old, Specs: to59}); rc != code.RouteNotForProduct {
		t.Fatalf("普通客户的老实例改到仅代理商的线路应回 73131，得到 %d", rc)
	}
	if s := instSpecs(f, old); s != `{"line_id": "58"}` || route_policy.InstanceRouteID(f.Ctx, old) != 0 {
		t.Fatalf("被拒后实例不应有变化：%s", s)
	}
	agentOld := instanceOn(f, atid, p, 0, 0, `{"line_id":"58"}`)
	if _, rc := Get().UpgradeServiceInstance(f.Ctx, f.Req(auid, atid), &service_instance.UpgradeServiceInstanceReq{Id: agentOld, Specs: to59}); rc != code.Success {
		t.Fatalf("代理商自己的老实例可以改到仅代理商的线路，得到 %d", rc)
	}
}
