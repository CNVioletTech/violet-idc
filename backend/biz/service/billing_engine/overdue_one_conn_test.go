package billing_engine

import (
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/testsupport"
)

// 账单逾期任务标完逾期再发通知：发通知要另查库，不能占着没读完的结果集去查（#124 base-04）。
func TestOverdueInvoices_OneConnection(t *testing.T) {
	f := newOverdueRenewFix(t)
	inv := func(name string, due time.Time) int64 {
		return f.one(`INSERT INTO invoices (tenant_id, invoice_no, status, subtotal, total_amount, billing_period_start, billing_period_end, due_at)
			VALUES ($1, $2, 0, 10, 10, NOW() - interval '1 month', NOW(), $3) RETURNING id`,
			f.tenant, "OC-"+name+f.sfx, due)
	}
	a, b, later := inv("a", time.Now().Add(-time.Hour)), inv("b", time.Now().Add(-time.Hour)), inv("c", time.Now().Add(24*time.Hour))
	t.Cleanup(func() {
		f.exec(`DELETE FROM notification_logs WHERE tenant_id = $1`, f.tenant)
		f.exec(`DELETE FROM tenant_messages WHERE tenant_id = $1`, f.tenant)
		f.exec(`DELETE FROM invoices WHERE tenant_id = $1`, f.tenant)
	})
	testsupport.OneConn(t)
	runOverdueCheck(f.ctx, &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7})
	for id, want := range map[int64]int64{a: 2, b: 2, later: 0} {
		if got := f.one(`SELECT status FROM invoices WHERE id = $1`, id); got != want {
			t.Errorf("账单 %d 状态 %d，应为 %d", id, got, want)
		}
	}
}
