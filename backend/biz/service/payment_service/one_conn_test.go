package payment_service

import (
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
)

// 处理付款通知只用一条数据库连接：连接池里只有一条，单条通知也处理得完（#124 base-04）。
// 对不上的不入账、照样提醒管理员；对得上的照常入账。
func TestGatewayPaid_OneConnection(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_onec_a")
	oldRenew := e.renewOrder(e.newInstance("88"))
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE order_items SET pricing_snapshot = pricing_snapshot - 'base' WHERE order_id = $1`, oldRenew); err != nil {
		t.Fatal(err)
	}
	amt, ch := e.newOrder("50"), e.newOrder("60")
	pAmt, pCh, pOld := e.mustPend(a.name, amt), e.mustPend(a.name, ch), e.mustPend(a.name, oldRenew)
	testsupport.OneConn(t)

	for _, c := range []struct {
		what, from, no, got string
		oid                 int64
	}{{"金额对不上", a.name, pAmt, "49.00", amt}, {"渠道对不上", "t_onec_b", pCh, "60.00", ch}} {
		if handleGatewayPaid(e.ctx, c.from, c.no, "T"+c.no, c.got) || e.paymentStatus(c.no) != 0 || e.orderStatus(c.oid) != 0 {
			t.Errorf("%s：不该入账，支付单 %d、订单 %d", c.what, e.paymentStatus(c.no), e.orderStatus(c.oid))
		}
		if !e.waitOpsNotice(e.orderNo(c.oid)) {
			t.Errorf("%s：没提醒管理员", c.what)
		}
	}
	// 对照：对得上的照常入账，包括升级以前开的续费单
	for _, c := range []struct {
		no, got string
		oid     int64
	}{{pAmt, "50.00", amt}, {pOld, "88.00", oldRenew}} {
		if !handleGatewayPaid(e.ctx, a.name, c.no, "T"+c.no, c.got) || e.paymentStatus(c.no) != 1 || e.orderStatus(c.oid) != 1 {
			t.Errorf("应入账：支付单 %d、订单 %d", e.paymentStatus(c.no), e.orderStatus(c.oid))
		}
	}
}
