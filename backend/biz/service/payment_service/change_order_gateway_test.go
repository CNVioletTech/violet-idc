package payment_service

// 续费单、升配单走在线渠道付款：开单以后机器变了的不发码；码已经发出去、钱已经收到的，记成没算进订单、可以退。

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// newInstance 一台运行中的月付机器，还有一个月到期。
func (e *gwEnv) newInstance(price string) int64 {
	e.t.Helper()
	pid := routefix.New(e.t).Product("manual", nil, price)
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price,
			purchased_at, current_cycle_start, current_cycle_end, expires_at, next_billing_at, billing_status, created_at, updated_at)
		VALUES ($1, $3, 'gw', '{"cpu": 2}'::jsonb, 1, 'prepaid', 'monthly', $2::numeric, NOW(), NOW(), NOW() + interval '1 month', NOW() + interval '1 month', NOW() + interval '1 month', 'normal', NOW(), NOW())
		RETURNING id`, e.tenantID, price, pid).Scan(&id); err != nil {
		e.t.Fatalf("seed instance: %v", err)
	}
	e.t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM order_items WHERE service_instance_id = $1`,
			`DELETE FROM pricing_snapshots WHERE service_instance_id = $1`,
			`DELETE FROM service_instances WHERE id = $1`,
		} {
			_, _ = globals.DB.Pool.Exec(context.Background(), q, id)
		}
	})
	return id
}

func (e *gwEnv) renewOrder(si int64) int64 {
	e.t.Helper()
	r, rc := service_instance_service.Get().RenewServiceInstance(e.ctx, e.reqCtx(""), &service_instance.RenewServiceInstanceReq{Id: si})
	if rc != code.Success || r.PayableAmount != "88.00" {
		e.t.Fatalf("续费下单 code=%d %+v", rc, r)
	}
	return r.OrderId
}

// 机器升过配了（单价变了）
func (e *gwEnv) reprice(si int64) {
	e.t.Helper()
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE service_instances SET current_price = 500, specs = '{"cpu": 16}'::jsonb WHERE id = $1`, si); err != nil {
		e.t.Fatal(err)
	}
}

func (e *gwEnv) months(si int64) (n int) {
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT ROUND(EXTRACT(EPOCH FROM expires_at - NOW()) / 86400 / 30.4)::int FROM service_instances WHERE id = $1`, si).Scan(&n)
	return n
}

func TestChangeOrder_Gateway_NoCodeAfterInstanceChanged(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_chg1_a")
	e.seedCash("30")
	si := e.newInstance("88")
	oid := e.renewOrder(si)
	e.reprice(si)
	for _, m := range []string{a.name, "balance+" + a.name} {
		if _, rc := e.payWith(m, oid); rc != code.OrderInstanceChanged {
			t.Errorf("%s：code=%d，应为 %d", m, rc, code.OrderInstanceChanged)
		}
	}
	if a.createCount() != 0 || e.countOrderPayments(oid) != 0 || e.cashBalance() != "30.00" {
		t.Errorf("不该向渠道下单、建支付单、冻余额：下单 %d 次，支付单 %d 张，余额 %s", a.createCount(), e.countOrderPayments(oid), e.cashBalance())
	}
}

func TestChangeOrder_Gateway_PaidAfterInstanceChanged_Unapplied(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a := e.newSwPay("t_chg2_a")
	e.seedCash("30")
	si := e.newInstance("88")
	full, part := e.renewOrder(si), e.renewOrder(si)
	p1 := e.mustPend(a.name, full)            // 整单 88
	p2 := e.mustPend("balance+"+a.name, part) // 余额 30 + 渠道 58
	e.reprice(si)
	for _, c := range []struct {
		no, amount string
		oid        int64
	}{{p1, "88.00", full}, {p2, "58.00", part}} {
		if !handleGatewayPaid(e.ctx, a.name, c.no, "T"+c.no, c.amount) || e.paymentStatus(c.no) != 1 {
			t.Fatalf("%s 收到了，应记下来", c.amount)
		}
		if e.orderStatus(c.oid) != 0 || e.duplicateReason(c.no) != "instance_changed" {
			t.Errorf("应记成没算进订单：order=%d reason=%q", e.orderStatus(c.oid), e.duplicateReason(c.no))
		}
		if !e.waitOpsNotice(e.orderNo(c.oid)) {
			t.Error("应发收款待核对提醒")
		}
		rm := "original"
		if _, rc := Get().CreateRefund(e.ctx, e.reqCtx(""), &payment.CreateRefundReq{PaymentId: e.paymentID(c.no), RefundAmount: c.amount, Reason: "没续上", RefundMethod: &rm}); rc != code.RefundSuccess {
			t.Errorf("没算进订单的那笔应能申请退款 code=%d", rc)
		}
		e.expireOrder(c.oid, "1 minute")
	}
	if n := e.months(si); n != 1 {
		t.Errorf("机器被续了：还剩 %d 个月", n)
	}
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(full) != 2 || e.orderStatus(part) != 2 || e.cashBalance() != "30.00" {
		t.Errorf("旧单应超时取消、冻结的余额退回：%d %d 余额 %s", e.orderStatus(full), e.orderStatus(part), e.cashBalance())
	}
}

// 对照：机器没变，渠道付款照常入账、续上。
func TestChangeOrder_Gateway_Unchanged_Settles(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_chg3_a")
	si := e.newInstance("88")
	oid := e.renewOrder(si)
	p := e.mustPend(a.name, oid)
	if !handleGatewayPaid(e.ctx, a.name, p, "T"+p, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatalf("应付清：order=%d", e.orderStatus(oid))
	}
	if err := service_instance_service.ProvisionFromOrder(e.ctx, oid); err != nil {
		t.Fatal(err)
	}
	if n := e.months(si); n != 2 {
		t.Errorf("应续上一个月，还剩 %d 个月", n)
	}
}
