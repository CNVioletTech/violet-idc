package order_service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
)

// 订单详情提示「线下付款被驳回」（v26-polish A3）：最近一张支付单是被驳回关闭的线下付款单时，
// 订单详情多一个 offline_payment_rejected；之后客户又发起了付款、或者最近那张是超时关闭的，就是 null。
func TestOfflineRejectedOnOrderDetail(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	stamp := time.Now().UnixNano() % 1e9
	var userID, tenantID, orderID int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("orj_user_%d", stamp)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, status) VALUES ($1, $2, 1) RETURNING id`,
		userID, fmt.Sprintf("orj_%d", stamp)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM payments WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM orders WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM users WHERE id = $1", userID)
	})
	orderNo := fmt.Sprintf("ORJ%d", stamp)
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
		VALUES ($1, $2, 'new', 0, 10, 10, NOW() + interval '1 day') RETURNING id`, tenantID, orderNo).Scan(&orderID); err != nil {
		t.Fatalf("seed order: %v", err)
	}
	seq := 0
	pay := func(method string) int64 {
		t.Helper()
		seq++
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, `
			INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, created_at, updated_at)
			VALUES ($1, $2, 'pay', 10, $3, 'order', $4, 0, NOW(), NOW()) RETURNING id`,
			fmt.Sprintf("ORJ%d-%d", stamp, seq), tenantID, method, orderID).Scan(&id); err != nil {
			t.Fatalf("seed payment: %v", err)
		}
		return id
	}

	if r := OfflineRejectedOf(ctx, orderID); r != nil {
		t.Fatalf("没有支付单时应为 nil: %+v", r)
	}
	p1 := pay("offline")
	if r := OfflineRejectedOf(ctx, orderID); r != nil {
		t.Fatalf("线下付款还在待审时应为 nil: %+v", r)
	}
	// 审批中心驳回：关闭这张支付单、记驳回原因（与 approval_service 线下入款驳回同一个入口）
	if ok, err := ClosePendingPayment(ctx, p1, "[线下入款驳回：银行流水里没有这笔转账]", "银行流水里没有这笔转账"); err != nil || !ok {
		t.Fatalf("驳回失败: %v %v", ok, err)
	}
	r := OfflineRejectedOf(ctx, orderID)
	if r == nil || r.PaymentID != p1 || r.PaymentMethod != "offline" || r.Reason != "银行流水里没有这笔转账" ||
		!strings.HasPrefix(r.PaymentNo, "ORJ") || r.RejectedAt == "" {
		t.Fatalf("被驳回后应给出驳回信息，得到 %+v", r)
	}
	// 回包：原字段平铺 + offline_payment_rejected
	raw, _ := sonic.Marshal(WithOfflineRejected(ctx, &order.OrderInfo{Id: orderID, OrderNo: orderNo, Status: 0}))
	s := string(raw)
	if !strings.Contains(s, `"order_no":"`+orderNo+`"`) || !strings.Contains(s, `"offline_payment_rejected":{"payment_id":`) ||
		!strings.Contains(s, `"reason":"银行流水里没有这笔转账"`) {
		t.Fatalf("订单详情回包不对: %s", s)
	}

	// 客户又发起了一次付款（换成 USDT）：最近那张不是被驳回的，不再提示
	p2 := pay("usdt")
	if r := OfflineRejectedOf(ctx, orderID); r != nil {
		t.Fatalf("之后又发起了付款，不该再提示: %+v", r)
	}
	// 这张超时关闭（不是驳回，没有 reject_reason）：也不提示
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE payments SET status = 3 WHERE id = $1`, p2); err != nil {
		t.Fatal(err)
	}
	if r := OfflineRejectedOf(ctx, orderID); r != nil {
		t.Fatalf("超时关闭的不是驳回，不该提示: %+v", r)
	}
	raw, _ = sonic.Marshal(WithOfflineRejected(ctx, &order.OrderInfo{Id: orderID, OrderNo: orderNo}))
	if !strings.Contains(string(raw), `"offline_payment_rejected":null`) {
		t.Fatalf("没有时应为 null: %s", raw)
	}
}
