package billing_engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

// TestAutoPayDoesNotStarveNewerInvoices 回归：扣不动的旧账单不得挡住新账单。
//
// 原实现是 `ORDER BY id ASC LIMIT 500` 取一页就收工。扣费失败的账单状态不变
// （0/2），于是每天都被重新取到同一个窗口里——而余额为 0 的欠费租户正是计费
// 系统的稳态人群，他们的账单会永久占住窗口最前面。攒够一页之后，排在后面的
// 新账单永远轮不到扣款：自动扣费对所有正常客户静默失效。
//
// 这里把分页粒度调到 2、造 3 张扣不动的旧账单 + 1 张能扣的新账单来复现：
// 旧实现只会取到前 2 张，新账单碰都碰不到。
// 需要真实 PostgreSQL（.env 的 APP_DATABASE_URL），连不上时跳过。
func TestAutoPayDoesNotStarveNewerInvoices(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	ts := time.Now().UnixNano()
	fx := seedBillingLoop(ctx, t, ts)
	defer fx.cleanup()

	origBatch := autoPayBatchSize
	autoPayBatchSize = 2
	defer func() { autoPayBatchSize = origBatch }()

	// 扣不动的租户：有租户、但没有任何资产账户，PayInvoice 必然失败。
	var deadUserID, deadTenantID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		fmt.Sprintf("starve_%d", ts)).Scan(&deadUserID); err != nil {
		t.Fatal(err)
	}
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		deadUserID, fmt.Sprintf("Starve Tenant %d", ts)).Scan(&deadTenantID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM invoices WHERE tenant_id = $1`, deadTenantID)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, deadTenantID)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, deadUserID)
	}()

	mkInvoice := func(tenantID int64, tag string) int64 {
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, `
			INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end,
			                      total_amount, paid_amount, adjustment_amount, subtotal, tax_amount,
			                      status, invoice_type, currency, due_at, created_at, updated_at)
			VALUES ($1, $2, NOW() - INTERVAL '1 month', NOW(),
			        10, 0, 0, 10, 0,
			        0, 'periodic', 'CNY', NOW() - INTERVAL '1 hour', NOW(), NOW())
			RETURNING id`,
			tenantID, fmt.Sprintf("STARVE-%d-%s", ts, tag)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// 3 张扣不动的在前（id 更小），1 张能扣的在后。
	for i := 0; i < 3; i++ {
		mkInvoice(deadTenantID, fmt.Sprintf("dead%d", i))
	}
	payableID := mkInvoice(fx.tenantID, "payable")
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM invoices WHERE id = $1`, payableID)
	}()

	runInvoiceAutoPay(ctx, &config.BillingConfig{})

	var status int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT status FROM invoices WHERE id = $1`, payableID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != 1 {
		t.Fatalf("排在扣不动账单后面的可扣账单 status=%d，want 1（paid）——旧账单把新账单饿死了", status)
	}
}
