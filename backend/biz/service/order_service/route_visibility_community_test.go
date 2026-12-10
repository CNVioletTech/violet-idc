package order_service

import (
	"testing"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/pkg/code"
)

// 社区版没有会员、代理商：可见范围只能存「不限」，存 1 / 2 回 73108。
func TestRouteVisibilityCommunity(t *testing.T) {
	f := routefix.New(t)
	zone := f.Zone(f.Region("北京"), "北京一区", 0)
	r := f.Route(zone, "线路", nil)
	for _, v := range []int16{1, 2} {
		v := v
		if fl := route_service.Update(f.Ctx, r, route_service.Input{Visibility: &v}); fl == nil || fl.Code != code.RouteVisibilityUnsupported {
			t.Fatalf("社区版保存可见范围 %d 应回 73108，得到 %+v", v, fl)
		}
	}
}
