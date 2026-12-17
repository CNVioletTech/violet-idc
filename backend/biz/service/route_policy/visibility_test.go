package route_policy

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/entity"
)

// 不连库的部分：不限对谁都可见；访客只看得到不限；未知取值看不到。
func TestVisibleWithoutDB(t *testing.T) {
	ctx := context.Background()
	r := &Info{Visibility: entity.RouteVisibleAll}
	if !Visible(ctx, r, Viewer{}) || !Visible(ctx, r, Viewer{TenantID: 5, LoggedIn: true}) {
		t.Fatal("不限应对访客和客户都可见")
	}
	for _, v := range []int16{entity.RouteVisibleMember, entity.RouteVisibleReseller} {
		if Visible(ctx, &Info{Visibility: v}, Viewer{}) {
			t.Fatalf("访客不应看到可见范围 %d 的线路", v)
		}
	}
	if Visible(ctx, &Info{Visibility: 9}, Viewer{TenantID: 5, LoggedIn: true}) {
		t.Fatal("未知的可见范围应看不到")
	}
}
