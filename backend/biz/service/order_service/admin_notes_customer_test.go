package order_service

// 安全检查（第三步一期）低危 2：订单的管理员备注（admin_notes：代客下单、调价、后台扣款留痕，
// 代客下单越过线路限制的说明也写在这里）不给客户看——客户端订单详情、列表（含开通结果页按订单号找单）
// 返回空串，开放接口 /api/open/v1/orders、/orders/:id 复用的是同一组 handler；管理端照旧返回。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

const secretNotes = "管理员代客下单（sfadmin）：内部备注-NOTE-SECRET\n代客下单越过线路限制：线路「代理内部专线」的可见范围不包括这个客户"

func TestOrderAdminNotesHiddenFromCustomer(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("sfnotes")
	c := f.Req(uid, tid)
	p := f.Product("manual", nil, "8.00")
	specs, _ := structpb.NewStruct(map[string]any{})
	cycle := int32(1)
	created, rc := Get().CreateOrder(f.Ctx, c, &order.CreateOrderReq{ProductId: p, Specs: specs, BillingType: 1, BillingCycle: &cycle})
	if rc != code.OrderSuccess {
		t.Fatalf("下单失败 %d", rc)
	}
	f.Exec(`UPDATE orders SET admin_notes = $2 WHERE id = $1`, created.OrderId, secretNotes)

	noNotes := func(what string, info *order.OrderInfo) {
		t.Helper()
		raw, _ := sonic.MarshalString(info)
		t.Logf("%s：admin_notes=%q", what, info.GetAdminNotes())
		if info.GetAdminNotes() != "" || strings.Contains(raw, "NOTE-SECRET") {
			t.Errorf("%s：客户不该看到管理员备注，得到 admin_notes=%q", what, info.GetAdminNotes())
		}
	}
	find := func(list []*order.OrderInfo) *order.OrderInfo {
		for _, o := range list {
			if o.GetId() == created.OrderId {
				return o
			}
		}
		t.Fatalf("列表里没有订单 %d", created.OrderId)
		return nil
	}

	// 客户端：订单详情、列表、按订单号找单
	info, rc := Get().GetOrder(f.Ctx, c, &order.GetOrderReq{Id: created.OrderId})
	if rc != code.OrderSuccess {
		t.Fatalf("订单详情 %d", rc)
	}
	noNotes("客户订单详情", info)
	list, rc := Get().ListOrder(f.Ctx, c, &order.ListOrderReq{})
	if rc != code.OrderSuccess {
		t.Fatalf("订单列表 %d", rc)
	}
	noNotes("客户订单列表", find(list.List))
	byNo := f.Req(uid, tid)
	byNo.Request.SetRequestURI("/api/v1/orders?order_no=" + created.OrderNo)
	list, rc = Get().ListOrder(f.Ctx, byNo, &order.ListOrderReq{})
	if rc != code.OrderSuccess {
		t.Fatalf("按订单号找单 %d", rc)
	}
	noNotes("客户按订单号找单", find(list.List))

	// 管理端照旧能看到
	admin := app.NewContext(0)
	ainfo, rc := Get().AdminGetOrder(f.Ctx, admin, &order.AdminGetOrderReq{Id: created.OrderId})
	if rc != code.OrderSuccess || ainfo.GetAdminNotes() != secretNotes {
		t.Fatalf("管理端订单详情应照旧带管理员备注，得到 rc=%d admin_notes=%q", rc, ainfo.GetAdminNotes())
	}
	alist, rc := Get().AdminListOrder(f.Ctx, admin, &order.AdminListOrderReq{TenantId: &tid})
	if rc != code.OrderSuccess {
		t.Fatalf("管理端订单列表 %d", rc)
	}
	if o := find(alist.List); o.GetAdminNotes() != secretNotes {
		t.Fatalf("管理端订单列表应照旧带管理员备注，得到 %q", o.GetAdminNotes())
	}
}
