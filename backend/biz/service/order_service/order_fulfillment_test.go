package order_service

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
)

func TestOrderFulfillmentFromExtra(t *testing.T) {
	cases := []struct {
		extra any
		want  string
	}{
		{nil, ""},
		{map[string]any{}, ""},
		{map[string]any{"fulfillment": "partial", "fulfillment_parts": map[string]any{"domain": "partial"}}, "partial"},
		{map[string]any{"fulfillment": "done"}, "done"},
		{map[string]any{"fulfillment": "failed"}, "failed"},
		{map[string]any{"fulfillment": "suspended"}, "suspended"},
		{map[string]any{"fulfillment": "processing"}, "processing"},
		{map[string]any{"fulfillment": "whatever"}, ""},
		{map[string]any{"fulfillment": 1}, ""},
		{"not-a-map", ""},
	}
	for _, c := range cases {
		if got := orderFulfillment(c.extra); got != c.want {
			t.Errorf("orderFulfillment(%v) = %q, want %q", c.extra, got, c.want)
		}
	}
}

// 冒烟 C-04：域名部分失败退款后，订单列表与详情都要带出 fulfillment，前端据此标「部分完成」。
// 空值也要出现在 JSON 里（约定：没有时返回空串，而不是没有这个字段）。
func TestOrderListAndDetailCarryFulfillment(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()

	plain := f.create(ctx, t, "")
	partial := f.create(ctx, t, "")
	if _, err := f.pool.Exec(ctx,
		`UPDATE orders SET extra = COALESCE(extra, '{}'::jsonb) || '{"fulfillment":"partial","fulfillment_parts":{"domain":"partial"}}'::jsonb WHERE id = $1`,
		partial.Id); err != nil {
		t.Fatal(err)
	}

	tid := f.tenantID
	list, rc := Get().AdminListOrder(ctx, f.c, &order.AdminListOrderReq{Page: 1, Limit: 20, TenantId: &tid})
	if rc != code.OrderSuccess {
		t.Fatalf("AdminListOrder code=%d", rc)
	}
	got := map[int64]string{}
	for _, it := range list.List {
		got[it.Id] = it.Fulfillment
	}
	if got[partial.Id] != "partial" || got[plain.Id] != "" {
		t.Fatalf("列表 fulfillment: partial=%q plain=%q", got[partial.Id], got[plain.Id])
	}

	detail, rc := Get().AdminGetOrder(ctx, f.c, &order.AdminGetOrderReq{Id: partial.Id})
	if rc != code.OrderSuccess || detail.Fulfillment != "partial" {
		t.Fatalf("详情 fulfillment: code=%d got=%q", rc, detail.GetFulfillment())
	}

	// 按单号精确查的那条路径（管理端搜索框）
	no := partial.OrderNo
	byNo, rc := Get().AdminListOrder(ctx, f.c, &order.AdminListOrderReq{Page: 1, Limit: 20, OrderNo: &no})
	if rc != code.OrderSuccess || len(byNo.List) != 1 || byNo.List[0].Fulfillment != "partial" {
		t.Fatalf("按单号查: code=%d list=%v", rc, byNo.GetList())
	}

	raw, _ := sonic.Marshal(&order.OrderInfo{Id: plain.Id})
	if !strings.Contains(string(raw), `"fulfillment":""`) {
		t.Fatalf("空值也要输出字段: %s", raw)
	}
}
