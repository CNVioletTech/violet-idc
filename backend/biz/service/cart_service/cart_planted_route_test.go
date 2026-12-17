package cart_service

// 旧版本（2.5.0.x）的加购会原样存客户传上来的 _ 开头的键，升级前塞进购物车的车行可以带任意 _route_id / _domain_id。
// 这些车行线路判定不通过、落到 unpricedLine，购物车列表补名字时不能把客户看不到的线路名、可用区名带出去：
//   - 别的商品上「仅代理商」的线路；
//   - 这个商品自己勾着、但可见范围不含这个客户的线路；
//   - 别的商品上的线路（就算对客户可见，也不是这一车商品的线路）。
// 这个商品勾着、客户看得到的线路照旧补名字（停用、关了前台显示也补，见 TestCartWithRoutes）；
// 客户当初选的线路后来被删了（删之前要先从商品上取消勾选），也照旧补名字。

import (
	"testing"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/pkg/code"
)

func TestCartListHidesForeignRouteNames(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("plantroute")
	reg := f.Region("华东")
	zone := f.Zone(reg, "上海一区-SECRET", 0)
	zoneMine := f.Zone(reg, "杭州一区", 0)

	// 别的商品上的线路：一条「仅代理商」，一条不限
	other := f.Product("manual", nil, "10.00")
	hidden := f.Route(zone, "代理内部专线-SECRET", map[string]string{"line_id": "99"})
	f.Exec(`UPDATE routes SET visibility = 2 WHERE id = $1`, hidden)
	otherPub := f.Route(zone, "别家线路-SECRET", map[string]string{"line_id": "98"})
	f.Tick(other, hidden, otherPub)

	// 客户自己车里的商品：勾了一条普通线路、一条「仅代理商」线路
	mine := f.Product("manual", nil, "10.00")
	pub := f.Route(zoneMine, "普通线路", map[string]string{"line_id": "1"})
	mineHidden := f.Route(zone, "本商品代理专线-SECRET", map[string]string{"line_id": "2"})
	f.Exec(`UPDATE routes SET visibility = 2 WHERE id = $1`, mineHidden)
	gone := f.Route(zoneMine, "已删线路", map[string]string{"line_id": "3"})
	f.Tick(mine, pub, mineHidden, gone)

	// 正常加购的车行：选的线路后来被取消勾选并删掉
	c := f.Req(uid, tid)
	if rc := Get().Add(f.Ctx, c, &AddReq{ProductId: mine, BillingType: 1, BillingCycle: 1, RouteId: i64(gone)}); rc != code.CartSuccess {
		t.Fatalf("加购失败 %d", rc)
	}
	if _, fl := route_service.SaveProductScope(f.Ctx, mine, route_service.SaveScopeInput{RouteIDs: []int64{pub, mineHidden}}); fl != nil {
		t.Fatal(fl)
	}
	if fl := route_service.Delete(f.Ctx, gone); fl != nil {
		t.Fatal(fl)
	}

	// 旧版本留下的车行：规格里带着客户看不到的线路编号（有的还带着那条线路的可用区）
	plant := func(routeID, domainID int64) int64 {
		return f.ID(`INSERT INTO cart_items (tenant_id, product_id, specs, quantity, billing_type, billing_cycle)
			VALUES ($1, $2, jsonb_strip_nulls(jsonb_build_object('_route_id', $3::bigint, '_domain_id', NULLIF($4::bigint, 0))), 1, 1, 1)
			RETURNING id`, tid, mine, routeID, domainID)
	}
	planted := map[int64]string{
		plant(hidden, 0):      "别的商品的仅代理商线路",
		plant(hidden, zone):   "别的商品的仅代理商线路（带可用区）",
		plant(mineHidden, 0):  "本商品勾着、但客户看不到的线路",
		plant(otherPub, 0):    "别的商品的线路",
		plant(otherPub, zone): "别的商品的线路（带可用区）",
	}

	res, rc := Get().List(f.Ctx, c)
	lines, _ := res["list"].([]CartLine)
	if len(lines) != len(planted)+1 {
		t.Fatalf("车里应有 %d 行，得到 rc=%d %+v", len(planted)+1, rc, lines)
	}
	for _, l := range lines {
		what, isPlanted := planted[l.Id]
		if !isPlanted {
			if !l.Unavailable || l.RouteId != gone || l.RouteName != "已删线路" || l.DomainName != "杭州一区" {
				t.Errorf("客户当初选的线路被删了，车行应标不可结算并照样带线路名和可用区名: %+v", l)
			}
			continue
		}
		if !l.Unavailable {
			t.Errorf("%s：车行应标不可结算: %+v", what, l)
		}
		if l.RouteName != "" || l.DomainName != "" {
			t.Errorf("%s：普通客户的购物车列表带出了看不到的线路名 / 可用区名：route_name=%q domain_name=%q", what, l.RouteName, l.DomainName)
		}
	}
}
