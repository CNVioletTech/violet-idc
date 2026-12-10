package route_service

// 线路管理（增删改查、开关、校验）的集成测试。需要真实 PostgreSQL，连不上就跳过。

import (
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"
)

func sp(s string) *string { return &s }
func ip(v int64) *int64   { return &v }
func bp(b bool) *bool     { return &b }

func TestRouteCRUD(t *testing.T) {
	f := routefix.New(t)
	region := f.Region("华南")
	zone := f.Zone(region, "广州一区", 0)
	zone2 := f.Zone(region, "广州二区", 0)

	// 必须挂可用区：地域不行
	if _, fl := Create(f.Ctx, Input{ZoneID: ip(region), Name: sp("x")}); fl == nil || fl.Code != code.RouteZoneInvalid {
		t.Fatalf("挂在地域上应回 73104，得到 %+v", fl)
	}
	if _, fl := Create(f.Ctx, Input{ZoneID: ip(zone)}); fl == nil || fl.Code != code.RouteNameRequired {
		t.Fatalf("没名字应回 73102，得到 %+v", fl)
	}
	if _, fl := Create(f.Ctx, Input{ZoneID: ip(zone), Name: sp("x"), BusinessLines: &[]string{"no-such-line"}}); fl == nil || fl.Code != code.RouteBusinessLineInvalid {
		t.Fatalf("不存在的业务线应回 73106，得到 %+v", fl)
	}
	if _, fl := Create(f.Ctx, Input{ZoneID: ip(zone), Name: sp("x"), UpstreamParams: &map[string]string{"Line ID": "1"}}); fl == nil || fl.Code != code.RouteUpstreamInvalid {
		t.Fatalf("非法的上游参数名应回 73110，得到 %+v", fl)
	}
	if _, fl := Create(f.Ctx, Input{ZoneID: ip(zone), Name: sp("x"), RetainDays: NullableInt{Set: true, Valid: true, Value: 0}}); fl == nil || fl.Code != code.RouteRetainDaysInvalid {
		t.Fatalf("保留天数 0 应回 73109，得到 %+v", fl)
	}
	bad := int16(7)
	if _, fl := Create(f.Ctx, Input{ZoneID: ip(zone), Name: sp("x"), Visibility: &bad}); fl == nil || fl.Code != code.RouteVisibilityInvalid {
		t.Fatalf("非法可见范围应回 73107，得到 %+v", fl)
	}

	code1 := "gz-bgp-" + f.Sfx
	id, fl := Create(f.Ctx, Input{ZoneID: ip(zone), Name: sp("BGP"), Code: sp(code1), Subtitle: sp("三网优化"),
		BusinessLines: &[]string{"vm"}, UpstreamParams: &map[string]string{"bridge": "vmbr1"},
		UpstreamLabels: &map[string]string{"bridge": "多线网桥", "nope": "丢掉"}})
	if fl != nil {
		t.Fatal(fl)
	}
	f.Later("DELETE FROM routes WHERE id = " + itoa(id))
	v, fl := Get(f.Ctx, id)
	if fl != nil || v.Name != "BGP" || v.ZoneName != "广州一区" || v.RegionName != "华南" || !v.ShowFront || !v.AllowNew || !v.AllowUpgrade ||
		!v.AllowRenew || v.Visibility != 0 || v.RetainDays != nil || v.Status != entity.RouteStatusEnabled ||
		len(v.BusinessLines) != 1 || v.UpstreamLabels["bridge"] != "多线网桥" || v.UpstreamLabels["nope"] != "" {
		t.Fatalf("新建后的默认值不对: %+v %+v", v, fl)
	}
	if _, fl := Create(f.Ctx, Input{ZoneID: ip(zone), Name: sp("重复"), Code: sp(code1)}); fl == nil || fl.Code != code.RouteCodeExists {
		t.Fatalf("编码重复应回 73103，得到 %+v", fl)
	}
	// 修改：没传的不改；保留天数传 null = 跟随全站
	if fl := Update(f.Ctx, id, Input{RetainDays: NullableInt{Set: true, Valid: true, Value: 3}, ZoneID: ip(zone2)}); fl != nil {
		t.Fatal(fl)
	}
	v, _ = Get(f.Ctx, id)
	if v.RetainDays == nil || *v.RetainDays != 3 || v.ZoneID != zone2 || v.Name != "BGP" || v.Subtitle != "三网优化" {
		t.Fatalf("修改后不对: %+v", v)
	}
	if fl := Update(f.Ctx, id, Input{RetainDays: NullableInt{Set: true}}); fl != nil {
		t.Fatal(fl)
	}
	if v, _ = Get(f.Ctx, id); v.RetainDays != nil {
		t.Fatalf("传 null 应回到跟随全站: %+v", v.RetainDays)
	}
	// 开关
	if fl := SetSwitches(f.Ctx, id, SwitchesInput{ShowFront: bp(false), AllowRenew: bp(false)}); fl != nil {
		t.Fatal(fl)
	}
	if v, _ = Get(f.Ctx, id); v.ShowFront || v.AllowRenew || !v.AllowNew || !v.AllowUpgrade {
		t.Fatalf("开关只改传了的: %+v", v)
	}
	st := int16(9)
	if fl := SetSwitches(f.Ctx, id, SwitchesInput{Status: &st}); fl == nil || fl.Code != code.RouteStatusInvalid {
		t.Fatalf("非法状态应回 73112，得到 %+v", fl)
	}
	// 列表：按可用区、业务线筛
	list, total, fl := List(f.Ctx, ListFilter{ZoneID: zone2})
	if fl != nil || total != 1 || len(list) != 1 || list[0].ID != id {
		t.Fatalf("按可用区筛不对: %d %+v %+v", total, list, fl)
	}
	if _, total, _ = List(f.Ctx, ListFilter{ZoneID: zone2, BusinessLine: "dedicated"}); total != 0 {
		t.Fatalf("业务线 dedicated 不该筛到只适用 vm 的线路")
	}
	if _, total, _ = List(f.Ctx, ListFilter{RegionID: region, BusinessLine: "vm", Keyword: "三网"}); total != 1 {
		t.Fatalf("按地域 + 业务线 + 关键字应筛到 1 条，得到 %d", total)
	}
	// 删除：软删、编码腾出来
	if fl := Delete(f.Ctx, id); fl != nil {
		t.Fatal(fl)
	}
	if _, fl := Get(f.Ctx, id); fl == nil || fl.Code != code.RouteNotFound {
		t.Fatalf("删了以后应查不到: %+v", fl)
	}
	id2, fl := Create(f.Ctx, Input{ZoneID: ip(zone), Name: sp("BGP"), Code: sp(code1)})
	if fl != nil {
		t.Fatalf("删了以后编码应能复用: %+v", fl)
	}
	f.Later("DELETE FROM routes WHERE id = " + itoa(id2))
}

// 代客下单取线路：列出商品可售的线路，标出客户自己买会不会被拦、代客下单能不能选。
func TestOrderRouteOptions(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("adminorder")
	region := f.Region("华南")
	zone := f.Zone(region, "广州一区", 0)
	soldOut := f.Zone(region, "广州二区", 0)
	f.Exec(`UPDATE zone_settings SET storefront_status = 'sold_out' WHERE zone_id = $1`, soldOut)
	ok := f.Route(zone, "BGP", nil)
	closed := f.Route(zone, "CN2", nil)
	so := f.Route(soldOut, "电信", nil)
	if fl := SetSwitches(f.Ctx, closed, SwitchesInput{AllowNew: bp(false)}); fl != nil {
		t.Fatal(fl)
	}
	p := f.Product("manual", nil, "10.00")
	if _, fl := SaveProductScope(f.Ctx, p, SaveScopeInput{RouteIDs: []int64{ok, closed, so}}); fl != nil {
		t.Fatal(fl)
	}
	o, fl := OrderRouteOptions(f.Ctx, p, tid)
	if fl != nil || !o.Enabled || len(o.List) != 3 {
		t.Fatalf("应列出 3 条: %+v %+v", o, fl)
	}
	want := map[int64]int{ok: 0, closed: code.RouteNewDisabled, so: code.RouteZoneUnavailable}
	for _, x := range o.List {
		if x.CustomerBlockCode != want[x.ID] || x.CustomerBlocked != (want[x.ID] != 0) || !x.AdminAllowed {
			t.Fatalf("线路 %d「%s」：客户拦不拦不对: %+v", x.ID, x.Name, x)
		}
	}
	// 没勾线路的商品：enabled=false
	plain := f.Product("manual", nil, "1.00")
	if o, _ := OrderRouteOptions(f.Ctx, plain, tid); o.Enabled || len(o.List) != 0 {
		t.Fatalf("没勾线路的商品不该有线路: %+v", o)
	}
	// 可售范围已经和开通位置对不上：代客下单也不能选
	ep := f.Endpoint("proxmox")
	pz := f.Zone(region, "广州三区", ep)
	pr := f.Route(pz, "联通", nil)
	pve := f.Product("proxmox", map[string]any{"endpoint_id": ep}, "20.00")
	if _, fl := SaveProductScope(f.Ctx, pve, SaveScopeInput{RouteIDs: []int64{pr}}); fl != nil {
		t.Fatal(fl)
	}
	f.Exec(`UPDATE zone_settings SET endpoint_id = 0 WHERE zone_id = $1`, pz)
	o, _ = OrderRouteOptions(f.Ctx, pve, tid)
	if len(o.List) != 1 || o.List[0].AdminAllowed || o.List[0].AdminReason == "" {
		t.Fatalf("对不上开通位置的线路代客下单也不能选: %+v", o.List)
	}
}
