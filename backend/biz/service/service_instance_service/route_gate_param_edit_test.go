package service_instance_service

// 管理员改了线路的上游参数以后，已归线路实例的变配（复查建议修第 2 条）：
// 「由线路决定的规格不许改」比的是实例现有的值，不是线路现在的上游参数；实例没有这个键才和线路比。
// 改上游参数时，线路上有未终止实例就在返回里给提示（不拦）。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestRouteParamEditedThenChange(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("edit")
	c := f.Req(uid, tid)
	zone := f.Zone(f.Region("华北"), "天津二区", 0)
	p := f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id"}`}, "10.00")
	f.SelectSpec(p, "line_id", "58", "59")
	f.SelectSpec(p, "cpu", "1", "2")
	r := f.Route(zone, "BGP", map[string]string{"line_id": "58"})
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r}}); fl != nil {
		t.Fatal(fl)
	}
	si := instanceOn(f, tid, p, r, zone, `{"line_id":"58","cpu":"1"}`)
	legacy := instanceOn(f, tid, p, r, zone, `{"cpu":"1"}`) // 老数据：规格里没存 line_id
	st := func(m map[string]any) *structpb.Struct { s, _ := structpb.NewStruct(m); return s }
	upgrade := func(id int64, m map[string]any) int {
		_, rc := Get().UpgradeServiceInstance(f.Ctx, c, &service_instance.UpgradeServiceInstanceReq{Id: id, Specs: st(m)})
		return rc
	}

	// 没改上游参数的修改：不提示
	name := "BGP 改名"
	imp, fl := route_service.UpdateWithImpact(f.Ctx, r, route_service.Input{Name: &name})
	if fl != nil || imp == nil || imp.UpstreamParamsChanged || len(imp.Notices) != 0 || imp.ActiveInstances != 2 {
		t.Fatalf("只改名字不该有上游参数的提示: %+v %+v", imp, fl)
	}
	// 上游参数原样提交（没变）：也不提示
	same := map[string]string{"line_id": "58"}
	if imp, fl = route_service.UpdateWithImpact(f.Ctx, r, route_service.Input{UpstreamParams: &same}); fl != nil || imp.UpstreamParamsChanged || len(imp.Notices) != 0 {
		t.Fatalf("上游参数没变不该提示: %+v %+v", imp, fl)
	}
	// 改上游参数 58 → 59：不拦，返回里说有 2 台实例受影响
	params := map[string]string{"line_id": "59"}
	imp, fl = route_service.UpdateWithImpact(f.Ctx, r, route_service.Input{UpstreamParams: &params})
	if fl != nil {
		t.Fatalf("改线路上游参数不该被拦: %+v", fl)
	}
	if !imp.UpstreamParamsChanged || imp.UpstreamAffectedInstances != 2 || len(imp.Notices) != 1 || !strings.Contains(imp.Notices[0], "2 台") {
		t.Fatalf("应提示 2 台实例受影响: %+v", imp)
	}
	t.Logf("提示：%s", imp.Notices[0])

	// 前端把整份规格带回（line_id 仍是实例现在的 58）只改 cpu：以前被拒 73142，现在放行
	if rc := upgrade(si, map[string]any{"line_id": "58", "cpu": "2"}); rc != code.Success {
		t.Fatalf("line_id 等于实例现有的值，只改 cpu 应放行，得到 %d", rc)
	}
	if s := instSpecs(f, si); s != `{"cpu": "2", "line_id": "58"}` {
		t.Fatalf("规格应只改了 cpu：%s", s)
	}
	// 客户把 line_id 改成线路的新值 59：以前放行（实例被搬到新的上游线路），现在拒 73142
	if rc := upgrade(si, map[string]any{"line_id": "59"}); rc != code.RouteKeyChangeNotAllowed {
		t.Fatalf("改成线路的新值应回 73142，得到 %d", rc)
	}
	if _, rc := Get().DowngradeServiceInstance(f.Ctx, c, &service_instance.DowngradeServiceInstanceReq{Id: si, Specs: st(map[string]any{"line_id": "59"})}); rc != code.RouteKeyChangeNotAllowed {
		t.Fatalf("降级里改成线路的新值同样应回 73142，得到 %d", rc)
	}
	if s := instSpecs(f, si); s != `{"cpu": "2", "line_id": "58"}` {
		t.Fatalf("被拒后规格不应变：%s", s)
	}
	// 实例规格里没有这个键（老数据）：退回到和线路比——等于线路的值放行，不等于拒
	if rc := upgrade(legacy, map[string]any{"line_id": "58"}); rc != code.RouteKeyChangeNotAllowed {
		t.Fatalf("实例没有 line_id 时和线路（59）比，58 应回 73142，得到 %d", rc)
	}
	if rc := upgrade(legacy, map[string]any{"line_id": "59", "cpu": "2"}); rc != code.Success {
		t.Fatalf("实例没有 line_id 时和线路（59）比，59 应放行，得到 %d", rc)
	}
}
