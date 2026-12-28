package migration_service

// 历史订单的状态、付款时间，以及「已开通过」标记。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/service/billing_engine"
	"Printf/backend_template/pkg/interop/migrate"
)

type orderRow struct {
	status  int16
	paid    string
	paidAt  int64
	claimed bool
}

func (fx *jobFx) order(id int64) orderRow {
	fx.t.Helper()
	var r orderRow
	var s string
	fx.one(&s, `SELECT concat_ws(' ', status, COALESCE(paid_amount, 0)::numeric(12,2), COALESCE(extract(epoch FROM paid_at), 0)::bigint, (COALESCE(extra->>'provisioned_at', '') <> '')) FROM orders WHERE id = $1`, id)
	if _, err := fmt.Sscan(s, &r.status, &r.paid, &r.paidAt, &r.claimed); err != nil {
		fx.t.Fatalf("读订单 %q: %v", s, err)
	}
	return r
}

func TestImportedOrderStates(t *testing.T) {
	fx := newJobFx(t)
	s := fx.site()
	s.invoices = []oldInvoice{
		{id: 10, client: 1, host: 3, status: "Paid", paidAt: 1700000100, amount: "100.00"},
		{id: 11, client: 1, host: 3, status: "Unpaid", amount: "200.00"},
		{id: 12, client: 1, host: 3, status: "Refunded", paidAt: 1700000300, amount: "300.00"},
		{id: 13, client: 1, host: 3, status: "Cancelled", amount: "400.00"},
	}
	s.orders = []oldOrder{
		{id: 20, client: 1, invoice: 10, status: "Active", amount: "100.00"},    // 付款时间只在账单上
		{id: 21, client: 1, invoice: 11, status: "Pending", amount: "200.00"},   // 没付
		{id: 22, client: 1, invoice: 12, status: "Active", amount: "300.00"},    // 退过款
		{id: 23, client: 1, invoice: 13, status: "Cancelled", amount: "400.00"}, // 取消
		{id: 24, client: 1, status: "Active", amount: "500.00"},                 // 哪儿都没有付款时间
	}
	j := fx.dryThenRun(s)
	for id, want := range map[int64]orderRow{
		20: {1, "100.00", 1700000100, true},
		21: {4, "0.00", 0, false},
		22: {3, "300.00", 1700000300, false},
		23: {4, "0.00", 0, false},
		24: {1, "500.00", 0, true},
	} {
		if got := fx.order(fx.link("order", id)); got != want {
			t.Errorf("老订单 %d：得到 %+v，想要 %+v", id, got, want)
		}
	}
	// 收入报表按付款时间归月，这一单算得进去
	var income string
	fx.one(&income, `SELECT COALESCE(SUM(paid_amount), 0)::numeric(12,2)::text FROM orders WHERE tenant_id = $1 AND status = 1 AND paid_at >= to_timestamp(1700000000) AND paid_at < to_timestamp(1700000200)`, fx.link("client", 1))
	if income != "100.00" {
		t.Errorf("按报表口径的收入应为 100.00，得到 %s", income)
	}
	if got := fx.issues(j, func(_, _, code, _ string, _ int64) bool { return code == IssueOrderNoPayTime }); len(got) != 1 {
		t.Errorf("没有付款时间的要汇总提醒一条，得到 %v", got)
	}
}

// V10 直接给出订单状态，写库口径相同。
func TestOrderState(t *testing.T) {
	for in, want := range map[string]string{"Paid": "1 9.00", "Refunded": "3 9.00", "Unpaid": "4 0", "Cancelled": "4 0", "": "4 0"} {
		st, paid := orderState(&migrate.Order{Status: in, Amount: "9"})
		if got := fmt.Sprintf("%d %s", st, paid); got != want {
			t.Errorf("%q → %s，想要 %s", in, got, want)
		}
	}
}

// 迁移前一刻刚付过款的续费单也落在开通对账的窗口里：老系统已经续过了，不能在这边再延一期。
func TestImportedPaidOrderIsNotProvisionedAgain(t *testing.T) {
	fx := newJobFx(t)
	s := fx.site()
	paid := time.Now().Add(-time.Hour).Unix()
	s.invoices = []oldInvoice{{id: 10, client: 1, host: 3, kind: "renew", status: "Paid", paidAt: paid, amount: "1000.00"}}
	s.orders = []oldOrder{{id: 20, client: 1, invoice: 10, status: "Active", amount: "1000.00"}}
	fx.run(s, ModeRun)
	oid, host := fx.link("order", 20), fx.link("host", 3)
	if n := fx.count(`SELECT COUNT(*) FROM orders o JOIN order_items oi ON oi.order_id = o.id WHERE o.id = $1 AND o.status = 1 AND oi.type = 'renew' AND oi.service_instance_id = $2
		AND o.paid_at > NOW() - interval '2 days' AND o.paid_at < NOW() - interval '3 minutes'`, oid, host); n != 1 {
		t.Fatal("前提不成立：应当是落在对账窗口里、关联着机器的已付续费单")
	}
	state := func() (due, claim string) {
		fx.one(&due, `SELECT expires_at::text FROM service_instances WHERE id = $1`, host)
		fx.one(&claim, `SELECT COALESCE(extra->>'provisioned_at', '') FROM orders WHERE id = $1`, oid)
		return
	}
	due, claim := state()
	if err := billing_engine.RunJob(fx.ctx, "provision_reconcile", 0); err != nil {
		t.Fatal(err)
	}
	if d, c := state(); d != due || c != claim {
		t.Errorf("开通对账又办了一遍：到期日 %s → %s，标记 %q → %q", due, d, claim, c)
	}
}
