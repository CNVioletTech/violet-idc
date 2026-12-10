package order_service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 定时任务 order_timeout 和后台「补跑」都调 RunOrderTimeout：取消超时订单之外，还要关掉放太久的线下充值单。
// 以前定时任务只取消订单（internal/app/billing_events.go），线下充值单 7 天自动关只有手动补跑才生效。
func TestRunOrderTimeoutAlsoClosesStaleRecharges(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	stamp := time.Now().UnixNano() % 1e9
	var userID, tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("ort_user_%d", stamp)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, status) VALUES ($1, $2, 1) RETURNING id`,
		userID, fmt.Sprintf("ort_%d", stamp)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	var oldVal *string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1 AND deleted_at IS NULL`, offlineRechargeExpireKey).Scan(&oldVal)
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, description, title, user_visible, config_group, type, sort_order)
		VALUES ($1, '7', '', '', false, '计费催收', 'text', 0)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, deleted_at = NULL`, offlineRechargeExpireKey); err != nil {
		t.Fatalf("set config: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM payments WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM orders WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM users WHERE id = $1", userID)
		if oldVal == nil {
			_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM config WHERE key = $1", offlineRechargeExpireKey)
		} else {
			_, _ = globals.DB.Pool.Exec(bg, "UPDATE config SET value = $2 WHERE key = $1", offlineRechargeExpireKey, *oldVal)
		}
	})
	var orderID int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
		VALUES ($1, $2, 'new', 0, 10, 10, NOW() - interval '1 hour') RETURNING id`, tenantID, fmt.Sprintf("ORT%d", stamp)).Scan(&orderID); err != nil {
		t.Fatalf("seed order: %v", err)
	}
	var stale int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, callback_data, created_at, updated_at)
		VALUES ($1, $2, 'recharge', 10, 'offline', 'asset_account', 1, 0, '{}'::jsonb, NOW() - interval '8 days', NOW()) RETURNING id`,
		fmt.Sprintf("ORT%d-1", stamp), tenantID).Scan(&stale); err != nil {
		t.Fatalf("seed payment: %v", err)
	}

	cancelled, closed := RunOrderTimeout(ctx)
	if cancelled < 1 || closed < 1 {
		t.Fatalf("RunOrderTimeout 应既取消超时订单又关闭超时充值单，得到 cancelled=%d closed=%d", cancelled, closed)
	}
	var orderStatus, payStatus int
	var remark string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, orderID).Scan(&orderStatus); err != nil {
		t.Fatal(err)
	}
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT status, COALESCE(remark, '') FROM payments WHERE id = $1`, stale).Scan(&payStatus, &remark); err != nil {
		t.Fatal(err)
	}
	if orderStatus == 0 {
		t.Fatalf("超时订单应被取消，状态仍是 0")
	}
	if payStatus != 3 || !strings.Contains(remark, "7 天内没有上传付款凭证，自动关闭") {
		t.Fatalf("放了 8 天的线下充值单应被关闭并注明原因，得到 %d %q", payStatus, remark)
	}
}
