package service_instance_service

// 已买实例的线路开关（第三步一期）：
//   - 关「续费」：客户手动续费、续费试算都拦（73140）；管理员后台续费照常；
//   - 关「升级」：客户升级、升级试算拦（73141）；降级不拦（降级被别的规则拦也不该是 73141）；
//   - 归了线路的实例，变配里不能改由线路决定的规格（V10 的 line_id，73142）；
//   - 没归线路的实例不受任何影响。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func bp(b bool) *bool { return &b }

// instanceOn 直接造一台运行中的包月实例，route > 0 时归到线路上。
func instanceOn(f *routefix.Fix, tenantID, productID, route, zone int64, specs string) int64 {
	si := f.ID(`INSERT INTO service_instances (tenant_id, product_id, domain_id, name, specs, status, billing_type, billing_cycle,
		current_price, purchased_at, expires_at, current_cycle_start, current_cycle_end, billing_status)
		VALUES ($1, $2, NULLIF($3, 0), '线路测试实例', $4::jsonb, 1, 'prepaid', 'monthly', 10, NOW(), NOW() + interval '20 days',
		        NOW() - interval '10 days', NOW() + interval '20 days', 'normal') RETURNING id`, tenantID, productID, zone, specs)
	if route > 0 {
		f.Exec(`INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id, source) VALUES ($1, $2, $3, 'order')`, si, route, zone)
	}
	return si
}

func TestRouteRenewUpgradeGates(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("gates")
	c := f.Req(uid, tid)
	zone := f.Zone(f.Region("华北"), "天津一区", 0)
	r := f.Route(zone, "BGP", map[string]string{"line_id": "58"})
	p := f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id"}`}, "10.00")
	f.SelectSpec(p, "line_id", "58", "59")
	si := instanceOn(f, tid, p, r, zone, `{"line_id":"58"}`)
	plain := instanceOn(f, tid, p, 0, 0, `{"line_id":"59"}`)

	svc := Get()
	renew := func(id int64) int {
		_, rc := svc.RenewServiceInstance(f.Ctx, c, &service_instance.RenewServiceInstanceReq{Id: id})
		return rc
	}
	renewPreview := func(id int64) int {
		_, rc := pricing_service.Get().RenewalPreview(f.Ctx, c, &pricing.RenewalPreviewReq{ServiceInstanceId: id, Cycles: 1})
		return rc
	}
	newSpecs, _ := structpb.NewStruct(map[string]any{"line_id": "59"})
	sameSpecs, _ := structpb.NewStruct(map[string]any{"line_id": "58"})
	upgradePreview := func(id int64) int {
		_, rc := pricing_service.Get().UpgradePreview(f.Ctx, c, &pricing.UpgradePreviewReq{ServiceInstanceId: id, NewSpecs: sameSpecs})
		return rc
	}

	// 开关全开：续费、续费试算正常
	if rc := renew(si); rc != code.Success {
		t.Fatalf("开关全开时续费应成功，得到 %d", rc)
	}
	if rc := renewPreview(si); rc != code.PricingSuccess && rc != code.Success {
		t.Fatalf("开关全开时续费试算应成功，得到 %d", rc)
	}
	// 改由线路决定的规格（line_id 58→59）→ 73142；降级同样拦
	if _, rc := svc.UpgradeServiceInstance(f.Ctx, c, &service_instance.UpgradeServiceInstanceReq{Id: si, Specs: newSpecs}); rc != code.RouteKeyChangeNotAllowed {
		t.Fatalf("升级里改 line_id 应回 73142，得到 %d", rc)
	}
	if _, rc := svc.DowngradeServiceInstance(f.Ctx, c, &service_instance.DowngradeServiceInstanceReq{Id: si, Specs: newSpecs}); rc != code.RouteKeyChangeNotAllowed {
		t.Fatalf("降级里改 line_id 应回 73142，得到 %d", rc)
	}

	// 关「续费」
	if fl := route_service.SetSwitches(f.Ctx, r, route_service.SwitchesInput{AllowRenew: bp(false)}); fl != nil {
		t.Fatal(fl)
	}
	if rc := renew(si); rc != code.RouteRenewDisabled {
		t.Fatalf("关了续费，客户续费应回 73140，得到 %d", rc)
	}
	if rc := renewPreview(si); rc != code.RouteRenewDisabled {
		t.Fatalf("关了续费，续费试算应回 73140，得到 %d", rc)
	}
	if _, rc := svc.AdminRenewServiceInstance(f.Ctx, nil, &service_instance.AdminRenewServiceInstanceReq{Id: si, BillingCycle: 1}); rc != code.Success {
		t.Fatalf("管理员后台续费不受线路开关影响，得到 %d", rc)
	}
	if rc := renew(plain); rc != code.Success {
		t.Fatalf("没归线路的实例续费不受影响，得到 %d", rc)
	}

	// 关「升级」
	if fl := route_service.SetSwitches(f.Ctx, r, route_service.SwitchesInput{AllowUpgrade: bp(false)}); fl != nil {
		t.Fatal(fl)
	}
	if _, rc := svc.UpgradeServiceInstance(f.Ctx, c, &service_instance.UpgradeServiceInstanceReq{Id: si, Specs: sameSpecs}); rc != code.RouteUpgradeDisabled {
		t.Fatalf("关了升级，升级应回 73141，得到 %d", rc)
	}
	if rc := upgradePreview(si); rc != code.RouteUpgradeDisabled {
		t.Fatalf("关了升级，升级试算应回 73141，得到 %d", rc)
	}
	if _, rc := svc.DowngradeServiceInstance(f.Ctx, c, &service_instance.DowngradeServiceInstanceReq{Id: si, Specs: sameSpecs}); rc == code.RouteUpgradeDisabled {
		t.Fatal("降级不该被「升级」开关拦")
	}
	if rc := upgradePreview(plain); rc == code.RouteUpgradeDisabled {
		t.Fatal("没归线路的实例升级试算不受影响")
	}
}
