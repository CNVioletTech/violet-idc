package order_service

// #100 第 1 项：订单 extra 里管理员写的留痕不给客户看——
//   - adjustments：管理员改价（AdminAdjustOrder）每次的原因、备注、管理员编号、改前改后的应付和周期；
//   - admin_created / admin_id / override_amount：代客下单（AdminCreateOrder）是谁下的、管理员成交价；
//   - raw：数据迁移时老系统订单行的原始列（魔方 V10 来源里带老系统的 admin_id）。
// 客户端订单详情、列表、按订单号找单（开放接口 /api/open/v1/orders、/orders/:id 复用同一组 handler）去掉这些键，
// 其余键（开放接口密钥、魔方兼容接口、自定义字段、迁移来源、待支付截止时间）照旧；管理端照旧返回全部。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func TestOrderAdminExtraHiddenFromCustomer(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("sfadjust")
	p := f.Product("manual", nil, "8.00")

	admin := app.NewContext(0)
	admin.Set("admin_id", int64(7))
	cycle := int32(1)
	override, remark := "6.00", "代客下单备注-EXTRA-SECRET"
	created, rc := Get().AdminCreateOrder(f.Ctx, admin, &order.AdminCreateOrderReq{
		TenantId: tid, ProductId: p, BillingType: 1, BillingCycle: &cycle, OverrideAmount: &override, Remark: &remark,
	})
	if rc != code.OrderSuccess || created == nil {
		t.Fatalf("代客下单失败 %d", rc)
	}
	pay, adjRemark := "5.00", "调价备注-EXTRA-SECRET"
	if _, rc := Get().AdminAdjustOrder(f.Ctx, admin, &order.AdminAdjustOrderReq{
		Id: created.Id, PayableAmount: &pay, Reason: "老客户让利-EXTRA-SECRET", Remark: &adjRemark,
	}); rc != code.OrderSuccess {
		t.Fatalf("调价失败 %d", rc)
	}
	// 其它来源写进 extra 的键：开放接口下单的密钥、魔方兼容接口、自定义字段、数据迁移
	f.Exec(`UPDATE orders SET extra = extra || $2::jsonb WHERE id = $1`, created.Id,
		`{"api_key_id": 99, "custom_fields": {"hostname": "web1"}, "zjmf": {"created_via": "zjmf"},
		  "source": "mofang10", "source_id": 123, "imported": true, "raw": {"admin_id": 3, "credit": "0.00", "note": "EXTRA-SECRET"}}`)

	hidden := []string{"adjustments", "admin_created", "admin_id", "override_amount", "raw"}
	kept := []string{"api_key_id", "custom_fields", "zjmf", "source", "source_id", "imported", "expires_at"}

	checkCustomer := func(what string, info *order.OrderInfo) {
		t.Helper()
		extra := info.GetExtra().AsMap()
		raw, _ := sonic.MarshalString(info)
		t.Logf("%s：extra=%v", what, extra)
		for _, k := range hidden {
			if _, ok := extra[k]; ok {
				t.Errorf("%s：客户不该看到 extra.%s", what, k)
			}
		}
		if strings.Contains(raw, "EXTRA-SECRET") {
			t.Errorf("%s：响应里还有管理员留痕：%s", what, raw)
		}
		for _, k := range kept {
			if _, ok := extra[k]; !ok {
				t.Errorf("%s：extra.%s 应照旧返回", what, k)
			}
		}
		if info.GetPayableAmount() != "5.00" || info.GetAdjustmentAmount() == "" {
			t.Errorf("%s：应付和调整额照旧返回，得到 payable=%q adjustment=%q", what, info.GetPayableAmount(), info.GetAdjustmentAmount())
		}
	}
	find := func(list []*order.OrderInfo) *order.OrderInfo {
		for _, o := range list {
			if o.GetId() == created.Id {
				return o
			}
		}
		t.Fatalf("列表里没有订单 %d", created.Id)
		return nil
	}

	// 客户端：订单详情、列表、按订单号找单
	c := f.Req(uid, tid)
	info, rc := Get().GetOrder(f.Ctx, c, &order.GetOrderReq{Id: created.Id})
	if rc != code.OrderSuccess {
		t.Fatalf("订单详情 %d", rc)
	}
	checkCustomer("客户订单详情", info)
	list, rc := Get().ListOrder(f.Ctx, c, &order.ListOrderReq{})
	if rc != code.OrderSuccess {
		t.Fatalf("订单列表 %d", rc)
	}
	checkCustomer("客户订单列表", find(list.List))
	byNo := f.Req(uid, tid)
	byNo.Request.SetRequestURI("/api/v1/orders?order_no=" + created.OrderNo)
	list, rc = Get().ListOrder(f.Ctx, byNo, &order.ListOrderReq{})
	if rc != code.OrderSuccess {
		t.Fatalf("按订单号找单 %d", rc)
	}
	checkCustomer("客户按订单号找单", find(list.List))

	// 管理端照旧全给
	checkAdmin := func(what string, info *order.OrderInfo) {
		t.Helper()
		extra := info.GetExtra().AsMap()
		for _, k := range append(append([]string{}, hidden...), kept...) {
			if _, ok := extra[k]; !ok {
				t.Errorf("%s：extra.%s 应照旧返回", what, k)
			}
		}
		adj, _ := extra["adjustments"].([]any)
		if len(adj) != 1 {
			t.Errorf("%s：extra.adjustments 应有 1 条，得到 %v", what, extra["adjustments"])
		}
	}
	ainfo, rc := Get().AdminGetOrder(f.Ctx, app.NewContext(0), &order.AdminGetOrderReq{Id: created.Id})
	if rc != code.OrderSuccess {
		t.Fatalf("管理端订单详情 %d", rc)
	}
	checkAdmin("管理端订单详情", ainfo)
	alist, rc := Get().AdminListOrder(f.Ctx, app.NewContext(0), &order.AdminListOrderReq{TenantId: &tid})
	if rc != code.OrderSuccess {
		t.Fatalf("管理端订单列表 %d", rc)
	}
	checkAdmin("管理端订单列表", find(alist.List))
}
