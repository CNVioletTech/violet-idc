package order_service

// 可售范围「空数组 = 全部取消（回到老模式）」（复查必须先修第 1 条）：
// 以前 route_ids 为空时内部是 nil 切片，pgx 编码成 SQL NULL，NOT (route_id = ANY(NULL)) 一行都不删，接口却回成功。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestRouteScopeClearedBackToLegacy(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("clear")
	zone := f.Zone(f.Region("华南"), "广州一区", 0)
	r1 := f.Route(zone, "BGP", nil)
	r2 := f.Route(zone, "CN2", nil)
	p := f.Product("manual", nil, "10.00")
	specs, _ := structpb.NewStruct(map[string]any{})
	buy := func() int {
		_, rc := Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: p, Specs: specs, BillingType: 1, BillingCycle: i32(1)})
		return rc
	}

	// 三种「空」都要清干净：[]、没传（nil）、清了以后再清一次
	for _, tc := range []struct {
		name string
		ids  []int64
	}{{"空数组", []int64{}}, {"nil（请求体没带 route_ids / 带 null）", nil}} {
		sc, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r1, r2}})
		if fl != nil || len(sc.Selected) != 2 {
			t.Fatalf("%s：先勾两条应成功: %+v", tc.name, fl)
		}
		if rc := buy(); rc != code.RouteRequired {
			t.Fatalf("%s：勾了线路后不带线路下单应回 73130，得到 %d", tc.name, rc)
		}
		sc, fl = route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: tc.ids})
		if fl != nil {
			t.Fatalf("%s：保存应成功: %+v", tc.name, fl)
		}
		if len(sc.Selected) != 0 {
			t.Fatalf("%s：返回里不应还有已勾线路，得到 %d 条", tc.name, len(sc.Selected))
		}
		routes, err := route_policy.ProductRoutes(f.Ctx, p)
		if err != nil || len(routes) != 0 || route_policy.HasRoutes(f.Ctx, p) {
			t.Fatalf("%s：库里不应还勾着线路：%d 条 err=%v", tc.name, len(routes), err)
		}
		if n := f.ID(`SELECT COUNT(*) FROM product_routes WHERE product_id = $1`, p); n != 0 {
			t.Fatalf("%s：product_routes 还剩 %d 行", tc.name, n)
		}
		if rc := buy(); rc != code.OrderSuccess {
			t.Fatalf("%s：回到老模式后不带线路应能下单，得到 %d", tc.name, rc)
		}
	}
	// 清空后线路不再被勾着，可以删
	if fl := route_service.Delete(f.Ctx, r1); fl != nil {
		t.Fatalf("清空可售范围后线路应能删: %+v", fl)
	}
	// 只去掉一部分的老路径没被改坏：勾 r2 → 仍只有 r2
	sc, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r2}})
	if fl != nil || len(sc.Selected) != 1 || sc.Selected[0].ID != r2 {
		t.Fatalf("重新勾一条: %+v %+v", sc, fl)
	}
}
