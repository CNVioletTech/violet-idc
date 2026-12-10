package order_service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 线下充值待支付单自动关闭（v26-polish B3）：对公转账 / USDT 的充值单放了 N 天（系统配置
// billing.offline_recharge_expire_days，出厂 7）、客户没传付款凭证、审批中心也没开始审的，随超时关闭任务一起关。
// 传了凭证的、开始审的、没到期的、订单的付款单、其他渠道都不动；配置填 0 不关（原来的行为）。
func TestCloseStaleOfflineRecharges(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	stamp := time.Now().UnixNano() % 1e9
	var userID, tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("orx_user_%d", stamp)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, status) VALUES ($1, $2, 1) RETURNING id`,
		userID, fmt.Sprintf("orx_%d", stamp)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	// 配置：测完还原成测试前的样子
	var oldVal *string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1 AND deleted_at IS NULL`, offlineRechargeExpireKey).Scan(&oldVal)
	setDays := func(v string) {
		t.Helper()
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO config (key, value, description, title, user_visible, config_group, type, sort_order)
			VALUES ($1, $2, '', '', false, '计费催收', 'text', 0)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, deleted_at = NULL`, offlineRechargeExpireKey, v); err != nil {
			t.Fatalf("set config: %v", err)
		}
	}
	var progress []int64
	t.Cleanup(func() {
		bg := context.Background()
		for _, id := range progress {
			_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM approval_progress WHERE biz_type = 'offline_payment' AND biz_id = $1", id)
		}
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
		VALUES ($1, $2, 'new', 0, 10, 10, NOW() + interval '1 day') RETURNING id`, tenantID, fmt.Sprintf("ORX%d", stamp)).Scan(&orderID); err != nil {
		t.Fatalf("seed order: %v", err)
	}
	seq := 0
	pay := func(typ, method, relType string, relID int64, age, voucher string) int64 {
		t.Helper()
		seq++
		cb := "{}"
		if voucher != "" {
			cb = fmt.Sprintf(`{"voucher_url":%q}`, voucher)
		}
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, `
			INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, callback_data, created_at, updated_at)
			VALUES ($1, $2, $3, 10, $4, NULLIF($5, ''), NULLIF($6, 0), 0, $7::jsonb, NOW() - $8::interval, NOW()) RETURNING id`,
			fmt.Sprintf("ORX%d-%d", stamp, seq), tenantID, typ, method, relType, relID, cb, age).Scan(&id); err != nil {
			t.Fatalf("seed payment: %v", err)
		}
		return id
	}
	state := func(id int64) (int, string, string) {
		var (
			st         int
			rm, reject string
		)
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT status, COALESCE(remark, ''), COALESCE(extra->>'reject_reason', '') FROM payments WHERE id = $1`, id).
			Scan(&st, &rm, &reject); err != nil {
			t.Fatal(err)
		}
		return st, rm, reject
	}

	setDays("0")
	staleOffline := pay("recharge", "offline", "asset_account", 1, "8 days", "")
	ClosePendingPayments(ctx)
	if st, _, _ := state(staleOffline); st != 0 {
		t.Fatalf("配置为 0 时不该自动关（原来的行为），得到 %d", st)
	}

	setDays("7")
	staleUSDT := pay("recharge", "usdt", "asset_account", 1, "8 days", "")
	withVoucher := pay("recharge", "offline", "asset_account", 1, "30 days", "https://img.example.com/v.png")
	recent := pay("recharge", "offline", "asset_account", 1, "6 days", "")
	inReview := pay("recharge", "offline", "asset_account", 1, "30 days", "")
	progress = append(progress, inReview)
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO approval_progress (biz_type, biz_id, steps, current_step, status, started_at, created_at, updated_at)
		VALUES ('offline_payment', $1, '[]'::jsonb, 2, 'pending', NOW(), NOW(), NOW())`, inReview); err != nil {
		t.Fatalf("seed approval progress: %v", err)
	}
	orderPay := pay("pay", "offline", "order", orderID, "30 days", "")
	manual := pay("recharge", "manual", "asset_account", 1, "30 days", "")

	ClosePendingPayments(ctx)
	for _, id := range []int64{staleOffline, staleUSDT} {
		st, rm, reject := state(id)
		if st != 3 || !strings.Contains(rm, "7 天内没有上传付款凭证，自动关闭") || reject != "" {
			t.Fatalf("放了 8 天、没传凭证也没开始审的线下充值单 %d 应关闭、注明原因、不算驳回，得到 %d %q %q", id, st, rm, reject)
		}
	}
	for name, id := range map[string]int64{"传了凭证": withVoucher, "没到 7 天": recent, "审批已开始": inReview,
		"订单付款单（随订单超时取消）": orderPay, "人工渠道": manual} {
		if st, _, _ := state(id); st != 0 {
			t.Fatalf("%s的待支付单不该被自动关，得到 %d", name, st)
		}
	}
}
