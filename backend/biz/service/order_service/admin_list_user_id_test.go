package order_service

// 2.6.0.0 #11：后台订单列表「租户」列下面显示用户 ID、点名字跳用户详情、搜索能按用户 ID 查。
// 列表每行带 user_id / username / tenant_name；user_id 筛选反查租户，查不到返回空集（不退回全量），
// 和订单号、状态等条件 AND 叠加。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestAdminListOrderByUserID(t *testing.T) {
	f := routefix.New(t)
	uidA, tidA := f.Tenant("uidfa")
	_, tidB := f.Tenant("uidfb")
	p := f.Product("manual", nil, "8.00")
	admin := app.NewContext(0)
	admin.Set("admin_id", int64(7))
	cycle := int32(1)
	create := func(tid int64) *order.OrderInfo {
		t.Helper()
		o, rc := Get().AdminCreateOrder(f.Ctx, admin, &order.AdminCreateOrderReq{TenantId: tid, ProductId: p, BillingType: 1, BillingCycle: &cycle})
		if rc != code.OrderSuccess || o == nil {
			t.Fatalf("代客下单失败 %d", rc)
		}
		return o
	}
	oa, ob := create(tidA), create(tidB)

	list := func(req *order.AdminListOrderReq) *order.AdminListOrderResp {
		t.Helper()
		req.Page, req.Limit = 1, 50
		resp, rc := Get().AdminListOrder(f.Ctx, app.NewContext(0), req)
		if rc != code.OrderSuccess || resp == nil {
			t.Fatalf("订单列表 %d", rc)
		}
		return resp
	}
	resp := list(&order.AdminListOrderReq{UserId: &uidA})
	if resp.Count != 1 || len(resp.List) != 1 || resp.List[0].Id != oa.Id {
		t.Fatalf("按用户 ID 应只有 A 的订单: count=%d", resp.Count)
	}
	if row := resp.List[0]; row.UserId != uidA || row.TenantId != tidA || row.TenantName == "" || row.Username == "" {
		t.Fatalf("行里要带 user_id / username / tenant_name（租户列下面的 ID n）: %+v", row)
	}
	// 和订单号叠加：A 的用户 ID + B 的订单号 → 空
	noB := ob.OrderNo
	if r := list(&order.AdminListOrderReq{UserId: &uidA, OrderNo: &noB}); r.Count != 0 || len(r.List) != 0 {
		t.Fatalf("用户 ID 和别人的订单号叠加应为空: %d", r.Count)
	}
	noA := oa.OrderNo
	if r := list(&order.AdminListOrderReq{UserId: &uidA, OrderNo: &noA}); r.Count != 1 || r.List[0].UserId != uidA {
		t.Fatalf("用户 ID + 自己的订单号: %d", r.Count)
	}
	// 查不到的用户 / 负数：空集，不是全量
	for _, bad := range []int64{-3, uidA + 100000000} {
		b := bad
		if r := list(&order.AdminListOrderReq{UserId: &b}); r.Count != 0 || len(r.List) != 0 {
			t.Fatalf("user_id=%d 应返回空集: %d", bad, r.Count)
		}
	}
}
