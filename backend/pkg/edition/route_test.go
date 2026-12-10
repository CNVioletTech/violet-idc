package edition

import "testing"

func TestRouteHas(t *testing.T) {
	for _, k := range []string{RouteManage, RouteSwitches, RouteProductScope, RouteStorefront, RouteRetainDays} {
		if !RouteHas(k) {
			t.Errorf("%s 两个版本都该有", k)
		}
	}
	// 可见范围的「仅会员」「仅代理商」、迁移小工具只在商业版
	for _, k := range []string{RouteVisibilityMember, RouteVisibilityAgent, RouteMigrateTools} {
		if RouteHas(k) != !IsCommunity() {
			t.Errorf("%s：社区版=%v 时 RouteHas=%v", k, IsCommunity(), RouteHas(k))
		}
	}
	if RouteHas("route.no_such_thing") {
		t.Error("没登记的键应一律 false")
	}
	if len(RouteCapabilities()) != 8 {
		t.Errorf("功能表应有 8 项，得到 %v", RouteCapabilities())
	}
}
