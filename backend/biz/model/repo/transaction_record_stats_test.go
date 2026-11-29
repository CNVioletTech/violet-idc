package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
)

// 冒烟 A-07 的口径护栏：本月消费 = 本月 payment + deduct 正数合计（余额与网关都算），
// 后台加款（adjust）、充值、提现、退款都不算，上个月的不算。
func TestTenantMonthConsumption(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()

	var userID, tenantID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		fmt.Sprintf("month_cons_%d", ts)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`,
		userID, fmt.Sprintf("month cons %d", ts)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM transaction_records WHERE tenant_id = $1`, tenantID)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	}()

	rows := []struct {
		typ, amount string
		lastMonth   bool
	}{
		{TxRecordTypePayment, "149.00", false},  // 余额付订单
		{TxRecordTypePayment, "50.00", false},   // 网关付订单
		{TxRecordTypeDeduct, "3.50", false},     // 按量扣费
		{TxRecordTypeAdjust, "-5000.00", false}, // 后台加款（平台视角记负）
		{TxRecordTypeRecharge, "300.00", false}, // 充值不是消费
		{TxRecordTypeRefund, "-25.67", false},   // 退款另列
		{TxRecordTypeWithdraw, "-10.00", false},
		{TxRecordTypePayment, "999.00", true}, // 上个月
	}
	for _, r := range rows {
		at := "NOW()"
		if r.lastMonth {
			at = "date_trunc('month', NOW()) - INTERVAL '1 day'"
		}
		if _, err := pool.Exec(ctx, `INSERT INTO transaction_records (tenant_id, type, amount, created_at)
			VALUES ($1, $2, $3::numeric, `+at+`)`, tenantID, r.typ, r.amount); err != nil {
			t.Fatalf("seed tr %s: %v", r.typ, err)
		}
	}
	if got := money.Normalize(TenantMonthConsumption(ctx, tenantID)); got != "202.50" {
		t.Fatalf("本月消费 = %s, want 202.50", got)
	}
}
