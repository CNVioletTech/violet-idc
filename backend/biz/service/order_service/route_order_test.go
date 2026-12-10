package order_service

// 线路（第三步一期）下单链路的集成测试：可售范围的保存规则、选购页三级树、下单带线路、订单与实例记线路、
// 新购开关（直接购买 / 开放 API 同一入口）、按规格推断线路、可用区不一致、事后变化拦单、代客下单越过限制、
// 没勾线路的老商品不受影响。需要真实 PostgreSQL，连不上就跳过。

import (
	"testing"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func i64(v int64) *int64 { return &v }
func i32(v int32) *int32 { return &v }

// buyAndProvision 客户下单 → 记已付款 → 开通（与支付成功后同一条路径），返回订单与实例。
func buyAndProvision(t *testing.T, f *routefix.Fix, userID, tenantID int64, req *order.CreateOrderReq) (*order.CreateOrderResp, int64) {
	t.Helper()
	resp, rc := Get().CreateOrder(f.Ctx, f.Req(userID, tenantID), req)
	if rc != code.OrderSuccess {
		t.Fatalf("下单失败 code=%d", rc)
	}
	if !repo.NewOrderRepo().MarkPaid(f.Ctx, resp.OrderId, "balance", resp.PayableAmount) {
		t.Fatal("记已付款失败")
	}
	if err := service_instance_service.ProvisionFromOrder(f.Ctx, resp.OrderId); err != nil {
		t.Fatalf("开通失败: %v", err)
	}
	var si int64
	if err := globals.DB.Pool.QueryRow(f.Ctx, `SELECT service_instance_id FROM order_items WHERE order_id = $1`, resp.OrderId).Scan(&si); err != nil || si <= 0 {
		t.Fatalf("订单 %d 没开出实例: %v", resp.OrderId, err)
	}
	return resp, si
}

func orderSnapshot(t *testing.T, f *routefix.Fix, orderID int64) map[string]any {
	t.Helper()
	items := repo.NewOrderRepo().FindItemsByOrderId(f.Ctx, orderID)
	if len(items) != 1 {
		t.Fatalf("订单 %d 明细数 %d", orderID, len(items))
	}
	m, _ := any(items[0].SpecsSnapshot).(map[string]any)
	return m
}

// TestRouteOrderFlow 验收 1、2、6：同一可用区两条线路，商品勾两条，选购页逐级可选，订单与实例记下并显示线路；
// 关「新购」后直接购买（含开放 API 下单，同一入口）被拒、老实例续费正常；没勾线路的商品不受影响。
func TestRouteOrderFlow(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("buyer")
	region := f.Region("华南")
	zone := f.Zone(region, "广州一区", 0)
	otherZone := f.Zone(region, "广州二区", 0)
	r1 := f.Route(zone, "BGP", nil)
	r2 := f.Route(zone, "CN2", nil)
	r3 := f.Route(otherZone, "电信", nil)

	// 手工交付的商品（不限可用区）和接入点一致规则的商品各一个
	manual := f.Product("manual", nil, "10.00")
	ep := f.Endpoint("proxmox")
	f.Exec(`UPDATE zone_settings SET endpoint_id = $2 WHERE zone_id = $1`, zone, ep)
	pve := f.Product("proxmox", map[string]any{"endpoint_id": ep}, "20.00")

	// ---- 可售范围：一期限制 ----
	if _, fl := route_service.SaveProductScope(f.Ctx, pve, route_service.SaveScopeInput{RouteIDs: []int64{r1, r2}}); fl != nil {
		t.Fatalf("同一可用区、接入点一致的两条线路应能勾上: %+v", fl)
	}
	if _, fl := route_service.SaveProductScope(f.Ctx, pve, route_service.SaveScopeInput{RouteIDs: []int64{r1, r3}}); fl == nil || fl.Code != code.RouteScopeInvalid {
		t.Fatalf("跨可用区应被拒 73121，得到 %+v", fl)
	} else {
		t.Logf("跨可用区被拒的原因：%s", fl.Detail)
	}
	if _, fl := route_service.SaveProductScope(f.Ctx, manual, route_service.SaveScopeInput{RouteIDs: []int64{r1, r2, r3}}); fl != nil {
		t.Fatalf("手工交付的商品应能跨可用区勾选: %+v", fl)
	}
	if _, fl := route_service.SaveProductScope(f.Ctx, manual, route_service.SaveScopeInput{RouteIDs: []int64{r1, r2}}); fl != nil {
		t.Fatalf("改回两条: %+v", fl)
	}

	// ---- 选购页：地域 → 可用区 → 线路 ----
	pl, fl := route_service.ProductPlacements(f.Ctx, manual, route_policy.Viewer{TenantID: tid, LoggedIn: true}, 1)
	if fl != nil || !pl.Enabled || len(pl.Regions) != 1 || len(pl.Regions[0].Zones) != 1 || len(pl.Regions[0].Zones[0].Routes) != 2 {
		t.Fatalf("选购页应是 1 个地域 / 1 个可用区 / 2 条线路: %+v %+v", pl, fl)
	}
	if z := pl.Regions[0].Zones[0]; z.ID != zone || z.Routes[0].ID != r1 || z.Routes[1].ID != r2 || !z.Routes[1].Purchasable {
		t.Fatalf("选购页内容不对: %+v", z)
	}

	// ---- 下单带线路：订单项快照记线路和可用区，开通后实例记线路 ----
	specs, _ := structpb.NewStruct(map[string]any{})
	resp, si := buyAndProvision(t, f, uid, tid, &order.CreateOrderReq{ProductId: manual, RouteId: i64(r2), Specs: specs,
		BillingType: 1, BillingCycle: i32(1)})
	snap := orderSnapshot(t, f, resp.OrderId)
	if route_policy.Int64Of(snap["_route_id"]) != r2 || route_policy.Int64Of(snap["_domain_id"]) != zone {
		t.Fatalf("订单项快照应记 _route_id=%d _domain_id=%d: %v", r2, zone, snap)
	}
	if got := route_policy.InstanceRouteID(f.Ctx, si); got != r2 {
		t.Fatalf("实例应归线路 %d，得到 %d", r2, got)
	}
	info, rc := service_instance_service.Get().AdminGetServiceInstance(f.Ctx, nil, &service_instance.AdminGetServiceInstanceReq{Id: si})
	if rc != code.Success || info.RouteId != r2 || info.RouteName != "CN2" || info.DomainId != zone || info.DomainName != "广州一区" || info.RegionName != "华南" {
		t.Fatalf("实例详情应显示 华南 / 广州一区 / CN2: %+v", info)
	}
	od, rc := Get().AdminGetOrder(f.Ctx, nil, &order.AdminGetOrderReq{Id: resp.OrderId})
	if rc != code.OrderSuccess && rc != code.Success || od.RouteId != r2 || od.RouteName != "CN2" || od.DomainName != "广州一区" || od.RegionName != "华南" {
		t.Fatalf("订单详情应显示线路: rc=%d %+v", rc, od)
	}
	// 规格里的内部键（_route_id / _domain_id）不出门：订单、实例、开通结果页的规格都不带，线路用单独的字段给
	// （这一单没买增值服务，所以也没有 _addons；带增值服务的见 TestSpecsOutputKeepsAddons）
	if od.Specs != nil {
		for k := range od.Specs.AsMap() {
			if k[0] == '_' {
				t.Fatalf("订单的规格不该带内部键 %s: %v", k, od.Specs.AsMap())
			}
		}
	}
	if info.Specs != nil {
		for k := range info.Specs.AsMap() {
			if k[0] == '_' {
				t.Fatalf("实例的规格不该带内部键 %s", k)
			}
		}
	}
	oi, _ := service_instance_service.OrderInstances(f.Ctx, tid, resp.OrderId)
	for _, x := range oi {
		for k := range x.Specs {
			if k[0] == '_' {
				t.Fatalf("开通结果页的规格不该带内部键 %s", k)
			}
		}
	}
	if snap := orderSnapshot(t, f, resp.OrderId); snap["_route_id"] == nil {
		t.Fatal("库里的订单项快照要原样留着 _route_id")
	}

	// ---- 客户传的可用区和线路对不上 → 拒 ----
	if _, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: manual, RouteId: i64(r1), DomainId: i64(otherZone),
		Specs: specs, BillingType: 1, BillingCycle: i32(1)}); rc != code.RouteDomainMismatch {
		t.Fatalf("可用区与线路不一致应拒 73136，得到 %d", rc)
	}
	// ---- 勾了线路的商品不带线路（也推不出来）→ 请选择线路 ----
	if _, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: manual, Specs: specs,
		BillingType: 1, BillingCycle: i32(1)}); rc != code.RouteRequired {
		t.Fatalf("没带线路应回 73130，得到 %d", rc)
	}
	// ---- 不在可售范围的线路 → 拒 ----
	if _, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: manual, RouteId: i64(r3), Specs: specs,
		BillingType: 1, BillingCycle: i32(1)}); rc != code.RouteNotForProduct {
		t.Fatalf("不在可售范围应回 73131，得到 %d", rc)
	}

	// ---- 关「新购」：直接购买、开放 API 下单（同一入口，请求上带 API Key）都被拒；选购页标停售 ----
	if fl := route_service.SetSwitches(f.Ctx, r2, route_service.SwitchesInput{AllowNew: boolp(false)}); fl != nil {
		t.Fatal(fl)
	}
	if _, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: manual, RouteId: i64(r2), Specs: specs,
		BillingType: 1, BillingCycle: i32(1)}); rc != code.RouteNewDisabled {
		t.Fatalf("关了新购应拒 73133，得到 %d", rc)
	}
	apiCtx := f.Req(uid, tid)
	apiCtx.Set(middleware.CtxKeyApiKeyID, int64(999999))
	if _, rc := Get().CreateOrder(f.Ctx, apiCtx, &order.CreateOrderReq{ProductId: manual, RouteId: i64(r2), Specs: specs,
		BillingType: 1, BillingCycle: i32(1)}); rc != code.RouteNewDisabled {
		t.Fatalf("开放 API 下单关了新购也应拒 73133，得到 %d", rc)
	}
	pl, _ = route_service.ProductPlacements(f.Ctx, manual, route_policy.Viewer{TenantID: tid, LoggedIn: true}, 1)
	if rt := pl.Regions[0].Zones[0].Routes[1]; rt.ID != r2 || rt.Purchasable || rt.Reason != "new_disabled" {
		t.Fatalf("选购页应把停止新购的线路标成不可买: %+v", rt)
	}
	// 老实例续费正常（关的是新购，不是续费）
	if _, rc := service_instance_service.Get().RenewServiceInstance(f.Ctx, f.Req(uid, tid),
		&service_instance.RenewServiceInstanceReq{Id: si}); rc != code.Success {
		t.Fatalf("关了新购，老实例续费应正常，得到 %d", rc)
	}

	// ---- 代客下单：越过新购开关，订单照建，带 route_notice，备注留痕 ----
	info2, notice, routeNotice, rc := Get().AdminCreateOrderWithNotices(f.Ctx, nil, &order.AdminCreateOrderReq{TenantId: tid, ProductId: manual,
		RouteId: i64(r2), Specs: specs, BillingType: 1, BillingCycle: i32(1)})
	if rc != code.OrderSuccess || info2 == nil || routeNotice == nil || notice != nil {
		t.Fatalf("代客下单应成功并带线路提示: rc=%d notice=%+v route=%+v", rc, notice, routeNotice)
	}
	if !contains(string(info2.AdminNotes), "越过线路限制") || info2.RouteId != r2 {
		t.Fatalf("代客下单的备注应留痕、订单应带线路: %q %+v", info2.AdminNotes, info2)
	}

	// ---- 没勾线路的老商品：不受影响，快照里没有线路键 ----
	old := f.Product("manual", nil, "5.00")
	oresp, osi := buyAndProvision(t, f, uid, tid, &order.CreateOrderReq{ProductId: old, DomainId: i64(zone), Specs: specs,
		BillingType: 1, BillingCycle: i32(1)})
	osnap := orderSnapshot(t, f, oresp.OrderId)
	if _, has := osnap["_route_id"]; has || route_policy.Int64Of(osnap["_domain_id"]) != zone || oresp.PayableAmount != "5.00" {
		t.Fatalf("老商品的快照应只有 _domain_id、价格不变: %v %s", osnap, oresp.PayableAmount)
	}
	if route_policy.InstanceRouteID(f.Ctx, osi) != 0 {
		t.Fatal("老商品的实例不应归线路")
	}
	if _, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: old, RouteId: i64(r1), Specs: specs,
		BillingType: 1, BillingCycle: i32(1)}); rc != code.RouteNotForProduct {
		t.Fatalf("没勾线路的商品带了 route_id 应拒 73131，得到 %d", rc)
	}
}

// TestRouteScopeDrift 事后变化（G-4）：可用区换了接入点后，已勾的线路不再满足限制——
// 可售范围查询逐条标出、下单拒单（73137）、选购页置灰。
func TestRouteScopeDrift(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("drift")
	region := f.Region("华东")
	ep := f.Endpoint("proxmox")
	ep2 := f.Endpoint("proxmox")
	zone := f.Zone(region, "上海一区", ep)
	r1 := f.Route(zone, "BGP", nil)
	p := f.Product("proxmox", map[string]any{"endpoint_id": ep}, "20.00")
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r1}}); fl != nil {
		t.Fatal(fl)
	}
	sc, _ := route_service.GetProductScope(f.Ctx, p)
	if !sc.ScopeOK || len(sc.Selected) != 1 || !sc.Selected[0].OK || sc.Product.Mode != route_policy.ModeSameZone {
		t.Fatalf("改之前应满足: %+v", sc)
	}
	// 可用区换了接入点
	f.Exec(`UPDATE zone_settings SET endpoint_id = $2 WHERE zone_id = $1`, zone, ep2)
	sc, _ = route_service.GetProductScope(f.Ctx, p)
	if sc.ScopeOK || sc.Selected[0].OK || !contains(sc.Selected[0].Reason, "不一致") {
		t.Fatalf("可售范围应标出不再满足及原因: %+v", sc)
	}
	specs, _ := structpb.NewStruct(map[string]any{})
	if _, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: p, RouteId: i64(r1), Specs: specs,
		BillingType: 1, BillingCycle: i32(1)}); rc != code.RouteScopeBroken {
		t.Fatalf("不再满足限制的线路下单应拒 73137，得到 %d", rc)
	}
	pl, _ := route_service.ProductPlacements(f.Ctx, p, route_policy.Viewer{TenantID: tid, LoggedIn: true}, 1)
	if rt := pl.Regions[0].Zones[0].Routes[0]; rt.Purchasable || rt.Reason != "unavailable" {
		t.Fatalf("选购页应置灰: %+v", rt)
	}
	// 接入点影响面：新接入点上标出受影响的商品
	routes, prods := route_service.EndpointImpact(f.Ctx, ep2)
	found := false
	for _, x := range prods {
		if x.ID == p && !x.ScopeOK && len(x.Problems) == 1 {
			found = true
		}
	}
	if len(routes) != 1 || routes[0].ID != r1 || !found {
		t.Fatalf("影响面应列出线路与受影响的商品: %+v %+v", routes, prods)
	}
	// 线路改可用区：会让勾了它的商品不满足 → 拒
	zone2 := f.Zone(region, "上海二区", ep2)
	f.Exec(`UPDATE zone_settings SET endpoint_id = $2 WHERE zone_id = $1`, zone, ep) // 先恢复
	if fl := route_service.Update(f.Ctx, r1, route_service.Input{ZoneID: i64(zone2)}); fl == nil || fl.Code != code.RouteZoneChangeConflict {
		t.Fatalf("线路换到接入点不一致的可用区应拒 73113，得到 %+v", fl)
	}
	// 删除：被商品勾着 → 拒
	if fl := route_service.Delete(f.Ctx, r1); fl == nil || fl.Code != code.RouteInUse {
		t.Fatalf("被勾着的线路删除应拒 73111，得到 %+v", fl)
	}
}

// TestRouteInferFromSpecs V10 转售：请求没带 route_id，按规格里的 line_id 唯一推断线路并注入；
// 带了 route_id 时线路的 line_id 覆盖客户传的值（上游收到的是所选线路）。
func TestRouteInferFromSpecs(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("v10")
	region := f.Region("香港")
	zone := f.Zone(region, "香港一区", 0)
	p := f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id"}`, "upstream_product_id": "1"}, "30.00")
	f.SelectSpec(p, "line_id", "58", "59")
	r58 := f.Route(zone, "CN2", map[string]string{"line_id": "58", "bridge": "vmbr1"})
	r59 := f.Route(zone, "BGP", map[string]string{"line_id": "59"})
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r58, r59}}); fl != nil {
		t.Fatal(fl)
	}
	// 没带 route_id，规格里选了 line_id=59 → 推断为 r59
	specs, _ := structpb.NewStruct(map[string]any{"line_id": "59"})
	resp, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: p, Specs: specs, BillingType: 1, BillingCycle: i32(1)})
	if rc != code.OrderSuccess {
		t.Fatalf("应按 line_id 推断出线路，得到 %d", rc)
	}
	snap := orderSnapshot(t, f, resp.OrderId)
	if route_policy.Int64Of(snap["_route_id"]) != r59 || snap["line_id"] != "59" {
		t.Fatalf("应推断为线路 %d: %v", r59, snap)
	}
	// 带了 route_id=r58，客户规格里 line_id=59 → 以线路为准注入 58
	resp, rc = Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: p, RouteId: i64(r58), Specs: specs, BillingType: 1, BillingCycle: i32(1)})
	if rc != code.OrderSuccess {
		t.Fatalf("下单失败 %d", rc)
	}
	if snap = orderSnapshot(t, f, resp.OrderId); snap["line_id"] != "58" || route_policy.Int64Of(snap["_route_id"]) != r58 {
		t.Fatalf("上游线路应是所选线路的 58: %v", snap)
	}
	pl, _ := route_service.ProductPlacements(f.Ctx, p, route_policy.Viewer{}, 0)
	if len(pl.HiddenSpecs) != 1 || pl.HiddenSpecs[0] != "line_id" {
		t.Fatalf("选购页应隐藏 line_id 规格: %+v", pl.HiddenSpecs)
	}
	// 每条线路带「由线路决定的规格的值」，只有会注入规格的键（商品没有 bridge 规格，不带出来）
	for _, rt := range pl.Regions[0].Zones[0].Routes {
		want := map[int64]string{r58: "58", r59: "59"}[rt.ID]
		if len(rt.SpecValues) != 1 || rt.SpecValues["line_id"] != want {
			t.Fatalf("线路 %d 的 spec_values 应只有 line_id=%s: %v", rt.ID, want, rt.SpecValues)
		}
	}
}

func boolp(b bool) *bool { return &b }

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

var _ = entity.RouteVisibleAll
