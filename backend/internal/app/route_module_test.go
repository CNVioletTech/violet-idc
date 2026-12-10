package app

import (
	"testing"

	"Printf/backend_template/biz/middleware"
)

// 代客下单取线路：有「订单-代客下单」或「商品-可售范围查看」任意一个就放行（替代点），
// 只有下单权限的角色不用再去勾可售范围的查看权限。
func TestOrderRouteOptionsAuthorityAnyOf(t *testing.T) {
	got := map[string]bool{}
	for _, a := range middleware.AuthorityAlternatives("admin:orders:route-options:get") {
		got[a] = true
	}
	if !got["admin:orders:post"] || !got["admin:products::routes:get"] || len(got) != 2 {
		t.Fatalf("替代点应是代客下单和可售范围查看: %v", got)
	}
	if a := middleware.PathToAuthority("/api/v1/admin/orders/route-options", "GET"); a != orderRouteOptionsAuthority {
		t.Fatalf("路由推出的权限点 %q 和登记的 %q 对不上", a, orderRouteOptionsAuthority)
	}
}
