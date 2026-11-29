package order_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// TestCancelExpiredOrders_ClosesPendingPayments 超时取消必须把订单和它名下
// 待支付的支付单一起收尾。
//
// 只改 orders 的话，那张 status=0 的 payments 会永远挂着，而支付网关回调
// （alipay_notify / wechat_notify）只认 status==0 就受理 —— 用户在订单被取消
// 之后仍然可以把这笔钱付掉：钱到账、订单是"已取消"、永远不会开通任何资源。
func TestCancelExpiredOrders_ClosesPendingPayments(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：清理数据的那几个 Cleanup 注册在后面，
	// 按 LIFO 会先跑，globals.Close 最后关连接。写成 defer 的话连接先关，
	// 清理时 globals.DB 已是 nil，当场空指针。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	stamp := time.Now().UnixNano()
	var userID, tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("ot_user_%d", stamp)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, status) VALUES ($1, $2, 1) RETURNING id`,
		userID, fmt.Sprintf("ot_%d", stamp)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM payments WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM orders WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM users WHERE id = $1", userID)
	})

	// 一张已过期的待支付订单 + 一张未过期的，验证只动前者
	newOrder := func(no string, expires string) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx,
			`INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
			 VALUES ($1, $2, 'new', 0, 10.00, 10.00, NOW() + $3::interval) RETURNING id`,
			tenantID, no, expires).Scan(&id); err != nil {
			t.Fatalf("seed order: %v", err)
		}
		return id
	}
	newPayment := func(orderID int64, no string) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx,
			`INSERT INTO payments (tenant_id, payment_no, type, amount, payment_method, status, related_type, related_id)
			 VALUES ($1, $2, 'order', 10.00, 'alipay', 0, 'order', $3) RETURNING id`,
			tenantID, no, orderID).Scan(&id); err != nil {
			t.Fatalf("seed payment: %v", err)
		}
		return id
	}

	expiredOrder := newOrder(fmt.Sprintf("OT-EXP-%d", stamp), "-1 hour")
	expiredPay := newPayment(expiredOrder, fmt.Sprintf("PAY-EXP-%d", stamp))
	liveOrder := newOrder(fmt.Sprintf("OT-LIVE-%d", stamp), "1 hour")
	livePay := newPayment(liveOrder, fmt.Sprintf("PAY-LIVE-%d", stamp))

	if n := CancelExpiredOrders(ctx); n < 1 {
		t.Fatalf("CancelExpiredOrders 返回 %d，至少应取消 1 单", n)
	}

	status := func(table string, id int64) int16 {
		t.Helper()
		var s int16
		if err := globals.DB.Pool.QueryRow(ctx,
			fmt.Sprintf("SELECT status FROM %s WHERE id = $1", table), id).Scan(&s); err != nil {
			t.Fatalf("read %s.%d status: %v", table, id, err)
		}
		return s
	}

	if got := status("orders", expiredOrder); got != 2 {
		t.Errorf("过期订单 status = %d, want 2(已取消)", got)
	}
	if got := status("payments", expiredPay); got != 3 {
		t.Errorf("过期订单的待支付单 status = %d, want 3(已关闭) —— 不关的话用户还能把钱付进来", got)
	}
	if got := status("orders", liveOrder); got != 0 {
		t.Errorf("未过期订单 status = %d, 不应被动到", got)
	}
	if got := status("payments", livePay); got != 0 {
		t.Errorf("未过期订单的支付单 status = %d, 不应被动到", got)
	}
}
