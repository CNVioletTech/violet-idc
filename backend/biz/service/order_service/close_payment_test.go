package order_service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 待支付单关闭：超时关闭（ClosePendingPayments）和按单关闭（ClosePendingPayment，审批中心驳回线下入款用）
// 走同一句状态变更。守的是：
//   - 超时关闭只关「不挂订单、非线下渠道、过期」的待支付单，备注不动（与抽出来之前一致）；
//     线下充值单另有一条更长的期限（2.6.0.0，closeStaleOfflineRecharges）；
//   - 按单关闭只动这一张、只动待支付的，备注追加原因；挂订单的支付单关掉后订单不动（仍待支付）；
//   - 两者都幂等，已支付的绝不碰。
func TestClosePendingPayment_SharedWithTimeoutClose(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	stamp := time.Now().UnixNano() % 1e9
	var userID, tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("cp_user_%d", stamp)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, status) VALUES ($1, $2, 1) RETURNING id`,
		userID, fmt.Sprintf("cp_%d", stamp)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM payments WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM orders WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM users WHERE id = $1", userID)
	})
	var orderID int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
		VALUES ($1, $2, 'new', 0, 10, 10, NOW() + interval '1 day') RETURNING id`, tenantID, fmt.Sprintf("CP%d", stamp)).Scan(&orderID); err != nil {
		t.Fatalf("seed order: %v", err)
	}
	pay := func(tag, typ, method, relType string, relID int64, status int, age string) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, `
			INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, remark, created_at, updated_at)
			VALUES ($1, $2, $3, 10, $4, NULLIF($5, ''), NULLIF($6, 0), $7, '原备注', NOW() - $8::interval, NOW()) RETURNING id`,
			fmt.Sprintf("CP%s%d", tag, stamp), tenantID, typ, method, relType, relID, status, age).Scan(&id); err != nil {
			t.Fatalf("seed payment %s: %v", tag, err)
		}
		return id
	}
	expiredRecharge := pay("A", "recharge", "alipay", "asset_account", 1, 0, "30 days")
	freshRecharge := pay("B", "recharge", "alipay", "asset_account", 1, 0, "0 seconds")
	expiredOffline := pay("C", "recharge", "offline", "asset_account", 1, 0, "30 days")
	orderOffline := pay("D", "pay", "offline", "order", orderID, 0, "0 seconds")
	paid := pay("E", "pay", "offline", "order", orderID, 1, "0 seconds")
	state := func(id int64) (int, string) {
		var st int
		var rm string
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT status, COALESCE(remark, '') FROM payments WHERE id = $1`, id).Scan(&st, &rm); err != nil {
			t.Fatal(err)
		}
		return st, rm
	}

	ClosePendingPayments(ctx)
	if st, rm := state(expiredRecharge); st != 3 || rm != "原备注" {
		t.Fatalf("过期的网关充值单应关闭且备注不动，得到 %d %q", st, rm)
	}
	for _, id := range []int64{freshRecharge, orderOffline} {
		if st, _ := state(id); st != 0 {
			t.Fatalf("支付单 %d 不该被超时关闭（未过期 / 挂订单），得到 %d", id, st)
		}
	}
	// 2.6.0.0 起：线下充值单放了 7 天以上、没传凭证也没开始审的，一并关闭（见 offline_recharge_expire_test.go）
	if st, rm := state(expiredOffline); st != 3 || !strings.Contains(rm, "没有上传付款凭证，自动关闭") {
		t.Fatalf("放了 30 天、没传凭证的线下充值单应关闭并注明原因，得到 %d %q", st, rm)
	}

	ok, err := ClosePendingPayment(ctx, orderOffline, "[线下入款驳回：没收到]", "没收到")
	if err != nil || !ok {
		t.Fatalf("按单关闭失败: %v %v", ok, err)
	}
	if st, rm := state(orderOffline); st != 3 || !strings.HasSuffix(rm, "原备注[线下入款驳回：没收到]") {
		t.Fatalf("按单关闭后应为已关闭、备注追加原因，得到 %d %q", st, rm)
	}
	var reason, timeoutExtra string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(extra->>'reject_reason', '') FROM payments WHERE id = $1`, orderOffline).Scan(&reason)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(extra::text, '') FROM payments WHERE id = $1`, expiredRecharge).Scan(&timeoutExtra)
	if reason != "没收到" || strings.Contains(timeoutExtra, "reject_reason") {
		t.Fatalf("驳回原因单独存在 extra.reject_reason（不带操作人）；超时关闭的不写，得到 %q / %q", reason, timeoutExtra)
	}
	var orderStatus int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, orderID).Scan(&orderStatus)
	if orderStatus != 0 {
		t.Fatalf("关支付单不动订单，订单应仍待支付，得到 %d", orderStatus)
	}
	if ok, _ := ClosePendingPayment(ctx, orderOffline, "[再关一次]", "x"); ok {
		t.Fatal("已关闭的再关应返回 false（幂等）")
	}
	if ok, _ := ClosePendingPayment(ctx, paid, "[x]", "x"); ok {
		t.Fatal("已支付的支付单绝不能被关")
	}
	if st, _ := state(paid); st != 1 {
		t.Fatalf("已支付的支付单被改了: %d", st)
	}
	if st, _ := state(freshRecharge); st != 0 {
		t.Fatalf("按单关闭只能动那一张")
	}
}
