package service_instance_service

// 没归线路的老实例经变配换线路（复查建议修第 1 条）：
// 商品勾了线路、实例没归线路时，请求改了「某条已勾线路会注入的键」，按新值推出目标线路、按新购口径判定；
// 推不出唯一线路也拒；不改这些键的变配照旧放行。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func isRouteCode(rc int) bool {
	return rc >= code.RouteInvalidRequest && rc <= code.RouteToolNothingToDo
}

func instSpecs(f *routefix.Fix, id int64) string {
	var s string
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT specs::text FROM service_instances WHERE id = $1`, id).Scan(&s)
	return s
}

func TestUnassignedInstanceSwitchRouteGate(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("unassigned")
	c := f.Req(uid, tid)
	zone := f.Zone(f.Region("华北"), "天津一区", 0)
	p := f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id"}`}, "10.00")
	f.SelectSpec(p, "line_id", "58", "59", "60")
	f.SelectSpec(p, "cpu", "1", "2")
	r58 := f.Route(zone, "普通", map[string]string{"line_id": "58"})
	r59 := f.Route(zone, "专线", map[string]string{"line_id": "59"})
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r58, r59}}); fl != nil {
		t.Fatal(fl)
	}
	svc := Get()
	st := func(m map[string]any) *structpb.Struct { s, _ := structpb.NewStruct(m); return s }
	upgrade := func(id int64, m map[string]any) int {
		_, rc := svc.UpgradeServiceInstance(f.Ctx, c, &service_instance.UpgradeServiceInstanceReq{Id: id, Specs: st(m)})
		return rc
	}
	downgrade := func(id int64, m map[string]any) int {
		_, rc := svc.DowngradeServiceInstance(f.Ctx, c, &service_instance.DowngradeServiceInstanceReq{Id: id, Specs: st(m)})
		return rc
	}
	preview := func(id int64, m map[string]any) int {
		_, rc := pricing_service.Get().UpgradePreview(f.Ctx, c, &pricing.UpgradePreviewReq{ServiceInstanceId: id, NewSpecs: st(m)})
		return rc
	}
	old := instanceOn(f, tid, p, 0, 0, `{"line_id":"58","cpu":"1"}`)
	to59 := map[string]any{"line_id": "59"}

	// 1) 目标线路关了新购 → 73133（升级、降级、升级试算都拦），实例规格不变、仍没归线路
	if fl := route_service.SetSwitches(f.Ctx, r59, route_service.SwitchesInput{AllowNew: bp(false)}); fl != nil {
		t.Fatal(fl)
	}
	if rc := upgrade(old, to59); rc != code.RouteNewDisabled {
		t.Fatalf("没归线路的实例改到停止新购的线路，升级应回 73133，得到 %d", rc)
	}
	if rc := downgrade(old, to59); rc != code.RouteNewDisabled {
		t.Fatalf("降级同样应回 73133，得到 %d", rc)
	}
	if rc := preview(old, to59); rc != code.RouteNewDisabled {
		t.Fatalf("升级试算同样应回 73133，得到 %d", rc)
	}
	if s := instSpecs(f, old); s != `{"cpu": "1", "line_id": "58"}` || route_policy.InstanceRouteID(f.Ctx, old) != 0 {
		t.Fatalf("被拒后实例不应有变化：%s", s)
	}

	// 2) 目标线路停用 → 73132
	two := int16(2)
	if fl := route_service.SetSwitches(f.Ctx, r59, route_service.SwitchesInput{AllowNew: bp(true), Status: &two}); fl != nil {
		t.Fatal(fl)
	}
	if rc := upgrade(old, to59); rc != code.RouteUnavailable {
		t.Fatalf("目标线路停用应回 73132，得到 %d", rc)
	}

	// 3) 目标线路开着新购、关了升级 → 升级 / 升级试算 73141；降级不看升级开关
	one := int16(1)
	if fl := route_service.SetSwitches(f.Ctx, r59, route_service.SwitchesInput{Status: &one, AllowUpgrade: bp(false)}); fl != nil {
		t.Fatal(fl)
	}
	if rc := upgrade(old, to59); rc != code.RouteUpgradeDisabled {
		t.Fatalf("目标线路关了升级，升级应回 73141，得到 %d", rc)
	}
	if rc := preview(old, to59); rc != code.RouteUpgradeDisabled {
		t.Fatalf("目标线路关了升级，升级试算应回 73141，得到 %d", rc)
	}
	forDown := instanceOn(f, tid, p, 0, 0, `{"line_id":"58","cpu":"1"}`) // 单独一台：降级成功会留下待生效规格
	if rc := downgrade(forDown, to59); isRouteCode(rc) {
		t.Fatalf("目标线路只关了升级，降级不该被线路拦，得到 %d", rc)
	}

	// 4) 新值对应不到任何线路（line_id=60 没有线路）→ 73142
	if rc := upgrade(old, map[string]any{"line_id": "60"}); rc != code.RouteKeyChangeNotAllowed {
		t.Fatalf("新值对应不到线路应回 73142，得到 %d", rc)
	}
	// 两条线路都对得上（再加一条 line_id=59 的）→ 推不出唯一线路，73142
	dup := f.Route(zone, "专线二", map[string]string{"line_id": "59"})
	f.Tick(p, dup)
	if rc := upgrade(old, to59); rc != code.RouteKeyChangeNotAllowed {
		t.Fatalf("新值对应到两条线路应回 73142，得到 %d", rc)
	}
	f.Exec(`DELETE FROM product_routes WHERE route_id = $1`, dup)

	// 5) 不改由线路决定的规格：照旧放行（只改 cpu；整份规格带回、line_id 不变且写成数字）
	if rc := upgrade(old, map[string]any{"cpu": "2"}); isRouteCode(rc) {
		t.Fatalf("只改 cpu 不该被线路拦，得到 %d", rc)
	}
	if rc := upgrade(old, map[string]any{"cpu": "2", "line_id": 58}); isRouteCode(rc) {
		t.Fatalf("整份规格带回、line_id 没变，不该被线路拦，得到 %d", rc)
	}
	if rc := preview(old, map[string]any{"cpu": "2", "line_id": "58"}); isRouteCode(rc) {
		t.Fatalf("升级试算：line_id 没变不该被线路拦，得到 %d", rc)
	}

	// 6) 目标线路全开：按新购口径能买，放行（实例规格改成 59）
	if fl := route_service.SetSwitches(f.Ctx, r59, route_service.SwitchesInput{AllowUpgrade: bp(true)}); fl != nil {
		t.Fatal(fl)
	}
	old2 := instanceOn(f, tid, p, 0, 0, `{"line_id":"58","cpu":"1"}`)
	if rc := upgrade(old2, to59); rc != code.Success {
		t.Fatalf("目标线路全开时应放行，得到 %d", rc)
	}
	if s := instSpecs(f, old2); s != `{"cpu": "1", "line_id": "59"}` {
		t.Fatalf("放行后规格应改成 59：%s", s)
	}

	// 7) 商品回到老模式（一条线路都不勾）：改 line_id 与改造前一样不受线路约束
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{}}); fl != nil {
		t.Fatal(fl)
	}
	if rc := upgrade(old, map[string]any{"line_id": "60"}); isRouteCode(rc) {
		t.Fatalf("没勾线路的商品不该被线路拦，得到 %d", rc)
	}
}
