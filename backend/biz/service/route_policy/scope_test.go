package route_policy

// 一期勾选限制、规格注入、按规格推断线路——纯函数，不连库。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
)

func route(id, zone, zoneEP int64, params map[string]string, lines ...string) *Info {
	if params == nil {
		params = map[string]string{}
	}
	if lines == nil {
		lines = []string{}
	}
	return &Info{ID: id, ZoneID: zone, ZoneName: "区" + string(rune('A'+zone%26)), Name: "线路" + string(rune('0'+id%10)),
		ZoneEndpointID: zoneEP, UpstreamParams: params, BusinessLines: lines, Status: entity.RouteStatusEnabled}
}

func channel(prov string, ep int64) *ProductChannel {
	return &ProductChannel{ProductID: 1, Name: "商品", Provisioner: prov, EndpointID: ep, LineKey: "vm",
		SpecOptions: map[string]map[string]bool{}, SpecMapKeys: map[string]bool{}}
}

func TestCheckScopeSameZone(t *testing.T) {
	pc := channel("proxmox", 7)
	// 同一可用区、可用区绑的就是商品的接入点 → 通过
	if r := CheckScope(pc, []*Info{route(1, 10, 7, nil), route(2, 10, 7, nil)}); !r.OK || r.Mode != ModeSameZone {
		t.Fatalf("同区同接入点应通过: %+v", r)
	}
	// 跨可用区 → 第二条不通过，原因说清是哪个可用区
	r := CheckScope(pc, []*Info{route(1, 10, 7, nil), route(2, 11, 7, nil)})
	if r.OK || r.Checks[0].OK == false || r.Checks[1].OK || !strings.Contains(r.Checks[1].Reason, "同一个可用区") {
		t.Fatalf("跨可用区应拦第二条: %+v", r)
	}
	// 可用区绑的接入点和商品不一致
	r = CheckScope(pc, []*Info{route(1, 10, 8, nil)})
	if r.OK || !strings.Contains(r.Checks[0].Reason, "不一致") {
		t.Fatalf("接入点不一致应拦: %+v", r)
	}
	// 可用区没绑接入点，商品选了
	r = CheckScope(pc, []*Info{route(1, 10, 0, nil)})
	if r.OK || !strings.Contains(r.Checks[0].Reason, "没有绑接入点") {
		t.Fatalf("可用区没绑接入点应拦: %+v", r)
	}
}

func TestCheckScopeProductWithoutEndpoint(t *testing.T) {
	// G-1：商品没选接入点（插件全局配置）。两边都没选算一致；可用区绑了而商品没选 → 拦，提示先给商品选同一个接入点
	pc := channel("proxmox", 0)
	if r := CheckScope(pc, []*Info{route(1, 10, 0, nil), route(2, 10, 0, nil)}); !r.OK {
		t.Fatalf("两边都没选接入点应通过: %+v", r)
	}
	r := CheckScope(pc, []*Info{route(1, 10, 5, nil)})
	if r.OK || !strings.Contains(r.Checks[0].Reason, "先给商品选同一个接入点") {
		t.Fatalf("可用区绑了接入点而商品没选应拦: %+v", r)
	}
	if r := CheckScope(pc, []*Info{route(1, 10, 0, nil), route(2, 11, 0, nil)}); r.OK {
		t.Fatalf("两边都没选接入点也只能同一个可用区: %+v", r)
	}
}

func TestCheckScopeManual(t *testing.T) {
	// G-2：手工交付不限可用区
	for _, prov := range []string{"", "manual"} {
		pc := channel(prov, 0)
		r := CheckScope(pc, []*Info{route(1, 10, 3, nil), route(2, 11, 0, nil), route(3, 12, 9, nil)})
		if !r.OK || r.Mode != ModeManual {
			t.Fatalf("手工交付（%q）应不限可用区: %+v", prov, r)
		}
	}
}

func TestCheckScopeBusinessLine(t *testing.T) {
	pc := channel("manual", 0)
	r := CheckScope(pc, []*Info{route(1, 10, 0, nil, "dedicated"), route(2, 10, 0, nil, "vm", "dedicated"), route(3, 10, 0, nil)})
	if r.OK || r.Checks[0].OK || r.Checks[0].Rule != "business_line" || !r.Checks[1].OK || !r.Checks[2].OK {
		t.Fatalf("业务线不适用的那条应拦，其余放行: %+v", r)
	}
}

func v10Channel() *ProductChannel {
	pc := channel("zjmf", 4)
	pc.SpecOptions["line_id"] = map[string]bool{"58": true, "59": true}
	pc.SpecOptions["data_center_id"] = map[string]bool{"3": true}
	pc.SpecOptions["bw"] = map[string]bool{}
	pc.SpecMapKeys["line_id"] = true
	pc.SpecMapKeys["data_center_id"] = true
	return pc
}

func TestCheckScopeV10(t *testing.T) {
	pc := v10Channel()
	if !pc.V10Capable() {
		t.Fatal("应识别为 V10 转售")
	}
	// 能对应到上游线路的可以跨可用区；可用区没绑接入点也行
	r := CheckScope(pc, []*Info{route(1, 10, 0, map[string]string{"line_id": "58"}),
		route(2, 11, 4, map[string]string{"line_id": "59", "data_center_id": "3"})})
	if !r.OK || r.Mode != ModeV10Line {
		t.Fatalf("V10 对应得上的线路应跨区通过: %+v", r)
	}
	// line_id 不在规格选项里 → 不通过（也不满足同区规则时原因两条都写）
	r = CheckScope(pc, []*Info{route(1, 10, 0, map[string]string{"line_id": "60"})})
	if r.OK || !strings.Contains(r.Checks[0].Reason, "line_id=60") {
		t.Fatalf("对应不到的上游线路应拦: %+v", r)
	}
	// 可用区绑了别的接入点 → 拦
	r = CheckScope(pc, []*Info{route(1, 10, 9, map[string]string{"line_id": "58"})})
	if r.OK {
		t.Fatalf("可用区绑了别的接入点应拦: %+v", r)
	}
	// 对应不到上游线路但和商品同区同接入点的线路：按同区规则放行
	r = CheckScope(pc, []*Info{route(1, 10, 4, nil), route(2, 11, 0, map[string]string{"line_id": "58"})})
	if !r.OK {
		t.Fatalf("不注入的线路按同区规则应放行: %+v", r)
	}
	// spec_map 没映射 line_id：注入也到不了上游 → 不算 V10，按同区规则
	pc.SpecMapKeys = map[string]bool{}
	if pc.V10Capable() {
		t.Fatal("spec_map 没有 line_id 不应算 V10")
	}
	if r := CheckScope(pc, []*Info{route(1, 10, 0, map[string]string{"line_id": "58"}), route(2, 11, 0, map[string]string{"line_id": "59"})}); r.OK {
		t.Fatalf("不是 V10 时跨区应拦: %+v", r)
	}
}

func TestInjectAndInfer(t *testing.T) {
	pc := v10Channel()
	r1 := route(1, 10, 0, map[string]string{"line_id": "58", "bridge": "vmbr1"})
	r2 := route(2, 10, 0, map[string]string{"line_id": "59", "data_center_id": "3"})
	specs := map[string]any{"line_id": "59", "cpu": 2}
	got := Inject(pc, r1, specs)
	if specs["line_id"] != "58" || got["line_id"] != "58" {
		t.Fatalf("应注入并覆盖 line_id: %v %v", specs, got)
	}
	if _, ok := specs["bridge"]; ok {
		t.Fatal("商品没有的规格（bridge）不应注入")
	}
	if Inject(pc, r1, nil) != nil {
		t.Fatal("specs 为 nil 时不注入")
	}
	if keys := InjectedKeys(pc, r2); strings.Join(keys, ",") != "data_center_id,line_id" {
		t.Fatalf("注入键不对: %v", keys)
	}
	// 推断：唯一匹配
	if r := inferRoute(pc, []*Info{r1, r2}, map[string]any{"line_id": "59", "data_center_id": "3"}); r != r2 {
		t.Fatalf("应推断为线路 2: %+v", r)
	}
	if r := inferRoute(pc, []*Info{r1, r2}, map[string]any{"line_id": "59"}); r != nil {
		t.Fatal("data_center_id 对不上不应推断")
	}
	// 两条都对得上 → 不推断
	r3 := route(3, 11, 0, map[string]string{"line_id": "58"})
	if r := inferRoute(pc, []*Info{r1, r3}, map[string]any{"line_id": "58"}); r != nil {
		t.Fatal("多条都对得上时不应推断")
	}
	// 没有注入键的线路（非 V10）不参与推断
	if r := inferRoute(channel("proxmox", 0), []*Info{route(1, 10, 0, nil)}, map[string]any{"cpu": 1}); r != nil {
		t.Fatal("没有注入键时不应推断")
	}
}

func TestZoneOnSaleAndPurchasable(t *testing.T) {
	r := route(1, 10, 0, nil)
	r.ZoneStatus, r.RegionStatus, r.ZoneStorefront, r.AllowNew = 1, 1, entity.ZoneStorefrontVisible, true
	if !Purchasable(r) {
		t.Fatal("正常线路应可买")
	}
	r.ZoneStorefront = entity.ZoneStorefrontHidden
	if !ZoneOnSale(r) {
		t.Fatal("可用区隐藏只影响列出，不拦下单")
	}
	r.ZoneStorefront = entity.ZoneStorefrontSoldOut
	if ZoneOnSale(r) {
		t.Fatal("可用区售罄应不能新购")
	}
	r.ZoneStorefront, r.RegionStatus = entity.ZoneStorefrontVisible, 2
	if ZoneOnSale(r) {
		t.Fatal("地域维护应不能新购")
	}
	r.RegionStatus, r.AllowNew = 1, false
	if Purchasable(r) {
		t.Fatal("关了新购应不能买")
	}
}
