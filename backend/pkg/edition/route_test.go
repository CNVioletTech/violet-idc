package edition

import "testing"

func TestRouteHas(t *testing.T) {
	for _, k := range []string{RouteManage, RouteSwitches, RouteProductScope, RouteStorefront, RouteRetainDays, RouteVisibilityMember, RouteVisibilityAgent, RouteMigrateTools} {
		if !RouteHas(k) {
			t.Errorf("%s 应该有（只有一个版本，登记了的全部都有）", k)
		}
	}
	if RouteHas("route.no_such_thing") {
		t.Error("没登记的键应一律 false")
	}
	if len(RouteCapabilities()) != 8 {
		t.Errorf("功能表应有 8 项，得到 %v", RouteCapabilities())
	}
}
