package order_service

// 接口返回的规格保留 _addons（复查建议修第 3 条）：它是已发布的开发者文档里的字段（买了哪些增值服务、单价），
// 订单和实例接口里没有别的字段能替代。_route_id / _domain_id 照旧不出门（有单独的字段）。
// 订单、实例、开通结果页是客户端、管理端、开放接口共用的出口。

import (
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestSpecsOutputKeepsAddons(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("addons")
	zone := f.Zone(f.Region("华南"), "广州一区", 0)
	r := f.Route(zone, "BGP", nil)
	check := func(name string, m map[string]any) {
		t.Helper()
		if m["_route_id"] != nil || m["_domain_id"] != nil {
			t.Fatalf("%s：规格不该带 _route_id / _domain_id: %v", name, m)
		}
		addons, _ := m["_addons"].([]any)
		if len(addons) != 1 {
			t.Fatalf("%s：规格应保留 _addons（1 项）: %v", name, m)
		}
		if a, _ := addons[0].(map[string]any); a == nil || a["name"] != "每日快照" {
			t.Fatalf("%s：_addons 的内容不对: %v", name, addons)
		}
	}
	// 勾了线路的商品、没勾线路的老商品各买一次带增值服务的
	for _, routed := range []bool{true, false} {
		p := f.Product("manual", nil, "10.00")
		addon := f.ID(`INSERT INTO product_addons (product_id, name, price, billing_type, status) VALUES ($1, '每日快照', 3, 1, 1) RETURNING id`, p)
		f.Later(fmt.Sprintf(`DELETE FROM product_addons WHERE id = %d`, addon))
		req := &order.CreateOrderReq{ProductId: p, BillingType: 1, BillingCycle: i32(1), AddonIds: []int64{addon}}
		req.Specs, _ = structpb.NewStruct(map[string]any{})
		if routed {
			if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r}}); fl != nil {
				t.Fatal(fl)
			}
			req.RouteId = i64(r)
		} else {
			req.DomainId = i64(zone)
		}
		resp, si := buyAndProvision(t, f, uid, tid, req)
		name := fmt.Sprintf("勾线路=%v", routed)
		if snap := orderSnapshot(t, f, resp.OrderId); snap["_addons"] == nil || snap["_domain_id"] == nil {
			t.Fatalf("%s：库里的快照应有 _addons、_domain_id: %v", name, snap)
		}
		od, rc := Get().AdminGetOrder(f.Ctx, nil, &order.AdminGetOrderReq{Id: resp.OrderId})
		if (rc != code.OrderSuccess && rc != code.Success) || od.Specs == nil || od.DomainId != zone {
			t.Fatalf("%s：取订单 rc=%d %+v", name, rc, od)
		}
		check(name+" 订单", od.Specs.AsMap())
		info, rc := service_instance_service.Get().AdminGetServiceInstance(f.Ctx, nil, &service_instance.AdminGetServiceInstanceReq{Id: si})
		if rc != code.Success || info.Specs == nil {
			t.Fatalf("%s：取实例 rc=%d", name, rc)
		}
		check(name+" 实例", info.Specs.AsMap())
		oi, _ := service_instance_service.OrderInstances(f.Ctx, tid, resp.OrderId)
		if len(oi) != 1 {
			t.Fatalf("%s：开通结果页应有 1 台: %d", name, len(oi))
		}
		check(name+" 开通结果页", oi[0].Specs)
	}
}
