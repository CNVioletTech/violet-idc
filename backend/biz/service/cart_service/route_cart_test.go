package cart_service

// 购物车带线路（第三步一期）：加购记线路与可用区、结算后订单项快照里有线路；
// 关「新购」后加购被拒，关之前已经在车里的结算也被拒；没勾线路的商品车行与改造前一样。

import (
	"testing"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func i64(v int64) *int64 { return &v }
func boolp(b bool) *bool { return &b }

func TestCartWithRoutes(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("cart")
	c := f.Req(uid, tid)
	zone := f.Zone(f.Region("华南"), "深圳一区", 0)
	r1 := f.Route(zone, "BGP", nil)
	r2 := f.Route(zone, "CN2", nil)
	p := f.Product("manual", nil, "10.00")
	old := f.Product("manual", nil, "6.00")
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r1, r2}}); fl != nil {
		t.Fatal(fl)
	}
	s := Get()
	// 勾了线路的商品不带线路 → 请选择线路
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1}); rc != code.RouteRequired {
		t.Fatalf("没带线路加购应回 73130，得到 %d", rc)
	}
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1, RouteId: i64(r1)}); rc != code.CartSuccess {
		t.Fatalf("带线路加购失败 %d", rc)
	}
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: old, BillingType: 1, BillingCycle: 1}); rc != code.CartSuccess {
		t.Fatalf("老商品加购失败 %d", rc)
	}
	// 车行记下线路、可用区；老商品车行什么都不多
	list, rc := s.List(f.Ctx, c)
	if rc != code.CartSuccess {
		t.Fatal(rc)
	}
	lines := list["list"].([]CartLine)
	if len(lines) != 2 {
		t.Fatalf("车里应有 2 行: %+v", lines)
	}
	for _, l := range lines {
		for k := range l.Specs {
			if k[0] == '_' {
				t.Fatalf("购物车返回的规格不该带内部键 %s: %v", k, l.Specs)
			}
		}
	}
	for _, l := range lines {
		switch l.ProductId {
		case p:
			if l.RouteId != r1 || l.RouteName != "BGP" || l.DomainId != zone || l.DomainName != "深圳一区" || l.Unavailable {
				t.Fatalf("线路车行不对: %+v", l)
			}
		case old:
			if l.RouteId != 0 || l.DomainId != 0 || l.UnitPrice != "6.00" {
				t.Fatalf("老商品车行不应多出线路 / 可用区: %+v", l)
			}
		}
	}

	// 关「新购」：再加购被拒；已经在车里的那行列表标不可结算、结算被拒
	if fl := route_service.SetSwitches(f.Ctx, r1, route_service.SwitchesInput{AllowNew: boolp(false)}); fl != nil {
		t.Fatal(fl)
	}
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1, RouteId: i64(r1)}); rc != code.RouteNewDisabled {
		t.Fatalf("关了新购加购应拒 73133，得到 %d", rc)
	}
	list, _ = s.List(f.Ctx, c)
	for _, l := range list["list"].([]CartLine) {
		if l.ProductId == p && (!l.Unavailable || l.UnavailableCode != code.RouteNewDisabled ||
			l.RouteId != r1 || l.RouteName != "BGP" || l.DomainId != zone || l.DomainName != "深圳一区") {
			t.Fatalf("关了新购的车行应标不可结算，并照样带线路名和可用区名: %+v", l)
		}
	}
	// 线路停用、关了前台显示（选购页上已经没有它）：车行照样带名字
	st := int16(2)
	if fl := route_service.SetSwitches(f.Ctx, r1, route_service.SwitchesInput{Status: &st, ShowFront: boolp(false)}); fl != nil {
		t.Fatal(fl)
	}
	list, _ = s.List(f.Ctx, c)
	for _, l := range list["list"].([]CartLine) {
		if l.ProductId == p && (!l.Unavailable || l.UnavailableCode != code.RouteUnavailable || l.RouteName != "BGP" || l.DomainName != "深圳一区") {
			t.Fatalf("停用的线路，车行也要带名字: %+v", l)
		}
	}
	st = 1
	if fl := route_service.SetSwitches(f.Ctx, r1, route_service.SwitchesInput{Status: &st, ShowFront: boolp(true)}); fl != nil {
		t.Fatal(fl)
	}
	if _, rc := s.Checkout(f.Ctx, c, &CheckoutReq{}); rc != code.RouteNewDisabled {
		t.Fatalf("关了新购结算应拒 73133，得到 %d", rc)
	}

	// 打开后结算成功：订单项快照里有线路与可用区
	if fl := route_service.SetSwitches(f.Ctx, r1, route_service.SwitchesInput{AllowNew: boolp(true)}); fl != nil {
		t.Fatal(fl)
	}
	out, rc := s.Checkout(f.Ctx, c, &CheckoutReq{})
	if rc != code.CartSuccess {
		t.Fatalf("结算失败 %d", rc)
	}
	items := repo.NewOrderRepo().FindItemsByOrderId(f.Ctx, out["order_id"].(int64))
	if len(items) != 2 {
		t.Fatalf("订单应有 2 行: %d", len(items))
	}
	for _, it := range items {
		m, _ := any(it.SpecsSnapshot).(map[string]any)
		switch it.ProductId {
		case p:
			if route_policy.Int64Of(m["_route_id"]) != r1 || route_policy.Int64Of(m["_domain_id"]) != zone {
				t.Fatalf("线路订单项快照不对: %v", m)
			}
		case old:
			if _, has := m["_route_id"]; has {
				t.Fatalf("老商品订单项不应有线路: %v", m)
			}
			if _, has := m["_domain_id"]; has {
				t.Fatalf("老商品没传可用区，订单项不应有 _domain_id: %v", m)
			}
		}
	}
	var n int
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT COUNT(*) FROM cart_items WHERE tenant_id = $1`, tid).Scan(&n)
	if n != 0 {
		t.Fatalf("结算后购物车应清空，还剩 %d", n)
	}
}

// TestCartLineSurvivesRouteAndProductChange 线路或商品变化以后，车里原有的行不再卡死（复查「可以以后再说」第 3 条）：
//   - 线路挪到同地域的另一个可用区：车行照常能结算，可用区跟着线路走（以前永远 73136）；
//   - 商品回到老模式（可售范围全部取消）：带 _route_id 的车行按老商品结算（以前 73131）；
//   - 商品还勾着线路、只是不含车行那条：照旧 73131，客户要重新选。
func TestCartLineSurvivesRouteAndProductChange(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("cartmove")
	c := f.Req(uid, tid)
	region := f.Region("华南")
	zone := f.Zone(region, "深圳一区", 0)
	zone2 := f.Zone(region, "深圳二区", 0)
	r1 := f.Route(zone, "BGP", nil)
	r2 := f.Route(zone, "CN2", nil)
	p := f.Product("manual", nil, "10.00")
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r1, r2}}); fl != nil {
		t.Fatal(fl)
	}
	s := Get()
	add := func() {
		t.Helper()
		if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1, RouteId: i64(r1)}); rc != code.CartSuccess {
			t.Fatalf("加购失败 %d", rc)
		}
	}
	only := func() CartLine {
		t.Helper()
		list, rc := s.List(f.Ctx, c)
		lines := list["list"].([]CartLine)
		if rc != code.CartSuccess || len(lines) != 1 {
			t.Fatalf("车里应有 1 行: rc=%d %+v", rc, lines)
		}
		return lines[0]
	}
	snapOf := func(orderID int64) map[string]any {
		items := repo.NewOrderRepo().FindItemsByOrderId(f.Ctx, orderID)
		if len(items) != 1 {
			t.Fatalf("订单应有 1 行: %d", len(items))
		}
		m, _ := any(items[0].SpecsSnapshot).(map[string]any)
		return m
	}

	// 1) 线路挪到另一个可用区
	add()
	if fl := route_service.Update(f.Ctx, r1, route_service.Input{ZoneID: i64(zone2)}); fl != nil {
		t.Fatalf("线路换可用区被拒: %+v", fl)
	}
	if l := only(); l.Unavailable || l.RouteId != r1 || l.DomainId != zone2 || l.DomainName != "深圳二区" {
		t.Fatalf("线路换可用区后，车行应照常可结算、可用区跟着线路: %+v", l)
	}
	out, rc := s.Checkout(f.Ctx, c, &CheckoutReq{})
	if rc != code.CartSuccess {
		t.Fatalf("线路换可用区后结算应成功，得到 %d", rc)
	}
	if m := snapOf(out["order_id"].(int64)); route_policy.Int64Of(m["_route_id"]) != r1 || route_policy.Int64Of(m["_domain_id"]) != zone2 {
		t.Fatalf("订单项快照应记线路现在的可用区 %d: %v", zone2, m)
	}
	// 客户自己传的可用区和线路对不上，加购 / 修改时照旧当场拒
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1, RouteId: i64(r1), DomainId: i64(zone)}); rc != code.RouteDomainMismatch {
		t.Fatalf("客户传的可用区和线路不一致应回 73136，得到 %d", rc)
	}

	// 2) 商品还勾着线路、只是不含车行那条：照旧 73131
	add()
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r2}}); fl != nil {
		t.Fatal(fl)
	}
	if l := only(); !l.Unavailable || l.UnavailableCode != code.RouteNotForProduct {
		t.Fatalf("线路被取消勾选（商品还有别的线路）应标 73131: %+v", l)
	}
	if _, rc := s.Checkout(f.Ctx, c, &CheckoutReq{}); rc != code.RouteNotForProduct {
		t.Fatalf("结算应回 73131，得到 %d", rc)
	}

	// 3) 商品回到老模式：车行按老商品结算，订单项没有 _route_id，可用区沿用车行记下的
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{}}); fl != nil {
		t.Fatal(fl)
	}
	if l := only(); l.Unavailable || l.RouteId != 0 || l.RouteName != "" || l.DomainId != zone2 || l.UnitPrice != "10.00" {
		t.Fatalf("商品回到老模式后车行应可结算、不再带线路: %+v", l)
	}
	out, rc = s.Checkout(f.Ctx, c, &CheckoutReq{})
	if rc != code.CartSuccess {
		t.Fatalf("商品回到老模式后结算应成功，得到 %d", rc)
	}
	m := snapOf(out["order_id"].(int64))
	if _, has := m["_route_id"]; has || route_policy.Int64Of(m["_domain_id"]) != zone2 {
		t.Fatalf("老模式的订单项不应有 _route_id、可用区沿用车行的: %v", m)
	}
}

// TestCartForgedDomainRejected 没勾线路的商品，车行上的 _domain_id 结算时要真的存在（复查「可以以后再说」第 5 条）。
// 旧版本的加购会原样存客户传的 _ 键，回滚期间或升级前就在车里的行可以带一个伪造的可用区。
func TestCartForgedDomainRejected(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("forged")
	c := f.Req(uid, tid)
	zone := f.Zone(f.Region("华南"), "深圳一区", 0)
	old := f.Product("manual", nil, "6.00")
	s := Get()
	// 模拟旧版本留下的车行：直接写库，带一个不存在的可用区
	row := f.ID(`INSERT INTO cart_items (tenant_id, product_id, specs, quantity, billing_type, billing_cycle)
		VALUES ($1, $2, '{"_domain_id": 987654321}'::jsonb, 1, 1, 1) RETURNING id`, tid, old)
	list, rc := s.List(f.Ctx, c)
	lines := list["list"].([]CartLine)
	if rc != code.CartSuccess || len(lines) != 1 || !lines[0].Unavailable || lines[0].UnavailableCode != code.InvalidDomainId {
		t.Fatalf("可用区不存在的车行应标不可结算（60724）: rc=%d %+v", rc, lines)
	}
	if _, rc := s.Checkout(f.Ctx, c, &CheckoutReq{}); rc != code.InvalidDomainId {
		t.Fatalf("可用区不存在的车行结算应回 60724，得到 %d", rc)
	}
	var orders int
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT COUNT(*) FROM orders WHERE tenant_id = $1`, tid).Scan(&orders)
	if orders != 0 {
		t.Fatalf("被拒的结算不应建单，得到 %d 张", orders)
	}
	// 已删除的可用区同样不认
	gone := f.Zone(f.Region("华南"), "已删除的区", 0)
	f.Exec(`UPDATE resource_domains SET deleted_at = NOW() WHERE id = $1`, gone)
	f.Exec(`UPDATE cart_items SET specs = jsonb_build_object('_domain_id', $2::bigint) WHERE id = $1`, row, gone)
	if _, rc := s.Checkout(f.Ctx, c, &CheckoutReq{}); rc != code.InvalidDomainId {
		t.Fatalf("可用区已删除的车行结算应回 60724，得到 %d", rc)
	}
	// 真实存在的可用区照常（与改造后的加购结果一样）
	f.Exec(`UPDATE cart_items SET specs = jsonb_build_object('_domain_id', $2::bigint) WHERE id = $1`, row, zone)
	if l := onlyCartLine(t, f, c); l.Unavailable || l.DomainId != zone || l.DomainName != "深圳一区" {
		t.Fatalf("可用区存在的车行应可结算: %+v", l)
	}
	if _, rc := s.Checkout(f.Ctx, c, &CheckoutReq{}); rc != code.CartSuccess {
		t.Fatalf("可用区存在的车行结算应成功，得到 %d", rc)
	}
}

func onlyCartLine(t *testing.T, f *routefix.Fix, c *app.RequestContext) CartLine {
	t.Helper()
	list, rc := Get().List(f.Ctx, c)
	lines := list["list"].([]CartLine)
	if rc != code.CartSuccess || len(lines) != 1 {
		t.Fatalf("车里应有 1 行: rc=%d %+v", rc, lines)
	}
	return lines[0]
}

// TestCartStoresInjectedSpecs 加购时把线路注入的规格值存进车行（复查「可以以后再说」第 6 条）：
// 换回旧版本后，旧版本结算会剔掉 _route_id、不认识线路，车行里得自己带着 line_id。
func TestCartStoresInjectedSpecs(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("inject")
	c := f.Req(uid, tid)
	zone := f.Zone(f.Region("香港"), "香港一区", 0)
	p := f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id"}`, "upstream_product_id": "1"}, "30.00")
	f.SelectSpec(p, "line_id", "58", "59")
	f.SelectSpec(p, "cpu", "1", "2")
	r58 := f.Route(zone, "CN2", map[string]string{"line_id": "58"})
	r59 := f.Route(zone, "BGP", map[string]string{"line_id": "59"})
	plain := f.Route(zone, "不注入的线路", nil)
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r58, r59}}); fl != nil {
		t.Fatal(fl)
	}
	f.Tick(p, plain) // 直接勾上（绕过限制校验），用来验证换到不注入的线路时旧值被去掉
	s := Get()
	stored := func() map[string]any {
		t.Helper()
		var raw string
		if err := globals.DB.Pool.QueryRow(f.Ctx, `SELECT specs::text FROM cart_items WHERE tenant_id = $1`, tid).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		_ = sonic.UnmarshalString(raw, &m)
		return m
	}
	// 选购页藏了 line_id，客户只传 cpu；车行里要有线路注入的 line_id=59
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1, RouteId: i64(r59), Specs: map[string]any{"cpu": "2"}}); rc != code.CartSuccess {
		t.Fatalf("加购失败 %d", rc)
	}
	if m := stored(); m["line_id"] != "59" || m["cpu"] != "2" || route_policy.Int64Of(m["_route_id"]) != r59 || route_policy.Int64Of(m["_domain_id"]) != zone {
		t.Fatalf("车行应存下注入的 line_id=59: %v", m)
	}
	// 模拟旧版本结算会做的事：剔掉 _ 开头的键以后，规格里仍有 line_id
	legacy := map[string]any{}
	for k, v := range stored() {
		if k[0] != '_' {
			legacy[k] = v
		}
	}
	if legacy["line_id"] != "59" {
		t.Fatalf("去掉内部键后（旧版本结算看到的规格）应仍有 line_id=59: %v", legacy)
	}
	// 修改车行换线路：line_id 跟着换成 58
	row := f.ID(`SELECT id FROM cart_items WHERE tenant_id = $1`, tid)
	if rc := s.Update(f.Ctx, c, row, &AddReq{RouteId: i64(r58)}); rc != code.CartSuccess {
		t.Fatalf("换线路失败 %d", rc)
	}
	if m := stored(); m["line_id"] != "58" || m["cpu"] != "2" || route_policy.Int64Of(m["_route_id"]) != r58 {
		t.Fatalf("换线路后车行的 line_id 应是 58: %v", m)
	}
	// 换到不注入规格的线路：原来那条线路注入的 line_id 去掉（它不是客户选的），客户选的 cpu 留着
	if rc := s.Update(f.Ctx, c, row, &AddReq{RouteId: i64(plain)}); rc != code.CartSuccess {
		t.Fatalf("换到不注入的线路失败 %d", rc)
	}
	if m := stored(); m["line_id"] != nil || m["cpu"] != "2" || route_policy.Int64Of(m["_route_id"]) != plain {
		t.Fatalf("换到不注入的线路后不应留着旧线路的 line_id: %v", m)
	}
	// 换回 59，再结算：订单项快照的 line_id 以结算时线路的值为准（管理员事后把线路改成 58 的另一个值也跟着走）
	if rc := s.Update(f.Ctx, c, row, &AddReq{RouteId: i64(r59)}); rc != code.CartSuccess {
		t.Fatalf("换回线路失败 %d", rc)
	}
	out, rc := s.Checkout(f.Ctx, c, &CheckoutReq{})
	if rc != code.CartSuccess {
		t.Fatalf("结算失败 %d", rc)
	}
	items := repo.NewOrderRepo().FindItemsByOrderId(f.Ctx, out["order_id"].(int64))
	m, _ := any(items[0].SpecsSnapshot).(map[string]any)
	if len(items) != 1 || m["line_id"] != "59" || route_policy.Int64Of(m["_route_id"]) != r59 {
		t.Fatalf("订单项快照应是 line_id=59、线路 %d: %v", r59, m)
	}
}
