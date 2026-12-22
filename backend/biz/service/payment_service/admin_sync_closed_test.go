package payment_service

// 主动查单补账（AdminSyncPayment）对已关闭的在线充值单也查单入账；其余终态不再回「支付操作成功」（cr-1210 pay-03）。
// 要测试库。

import (
	"context"
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

// syncPaidPay 在线渠道：下单给跳转地址；查单回「已支付」（客户付了钱，回调没到）。
type syncPaidPay struct {
	planPay
	amount string
}

func (p *syncPaidPay) CreatePayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	return &plugin.PaymentResult{PayURL: "https://pay.example.com/submit.php?out_trade_no=" + req.OutTradeNo}, nil
}
func (p *syncPaidPay) PlanPayment(context.Context, plugin.PaymentRequest) (*plugin.PaymentPlan, error) {
	return nil, nil
}
func (p *syncPaidPay) Query(_ context.Context, no string) (*plugin.PaymentQueryResult, error) {
	return &plugin.PaymentQueryResult{GatewayTradeNo: "EP" + no, Paid: true, TotalAmount: p.amount}, nil
}

func TestAdminSyncPayment_ClosedRechargePaidAtGateway_Credits(t *testing.T) {
	e := newGwEnv(t)
	fake := &syncPaidPay{planPay: planPay{name: "t_sync_epay"}, amount: "66.00"}
	if !plugin.Replace(fake) {
		t.Fatal("register fake plugin failed")
	}
	t.Cleanup(func() { plugin.Unregister(fake.name) })
	if err := e.pm.SetEnabled(e.ctx, fake.name, true); err != nil {
		t.Fatal(err)
	}
	resp, rc := asset_service.Get().Recharge(e.ctx, e.reqCtx(""), &asset.RechargeReq{Amount: "66", PayMethod: fake.name})
	if rc != code.RechargeSuccess || resp.PaymentNo == "" {
		t.Fatalf("充值建单失败 code=%d %+v", rc, resp)
	}
	// 客户付了钱、回调没到；过了 3 小时，定时任务把这张在线充值单按超时关掉
	var pid int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `UPDATE payments SET created_at = NOW() - interval '3 hours' WHERE payment_no = $1 RETURNING id`,
		resp.PaymentNo).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	order_service.RunOrderTimeout(e.ctx)
	if st := e.paymentStatus(resp.PaymentNo); st != 3 {
		t.Fatalf("前提：超时的在线充值单应被定时任务关掉，得到 status=%d", st)
	}

	before := e.cashBalance()
	_, c2 := Get().AdminSyncPayment(e.ctx, app.NewContext(1), &payment.AdminSyncPaymentReq{Id: pid})
	after := e.cashBalance()
	if c2 != code.PaymentModSuccess || e.paymentStatus(resp.PaymentNo) != 1 || after != "66.00" {
		t.Fatalf("网关说已付，补单应入账：code=%d status=%d 余额 %s → %s", c2, e.paymentStatus(resp.PaymentNo), before, after)
	}
	// 再补一次：已入账，不重复入账，也不回「操作成功」
	_, c3 := Get().AdminSyncPayment(e.ctx, app.NewContext(1), &payment.AdminSyncPaymentReq{Id: pid})
	if c3 != code.PaymentModAlreadyConfirmed || e.cashBalance() != "66.00" {
		t.Fatalf("已入账的单再补：应回 %d 且不重复入账，得到 code=%d 余额 %s", code.PaymentModAlreadyConfirmed, c3, e.cashBalance())
	}
}

// 已关闭的订单支付单：2.6.3.1 复核 P2-1 起补单照样去网关查（查到已付由回调同一条链路定算不算进订单）；
// 查不了（这里渠道插件没启用）就回错，不能回「支付操作成功」，单子不动。
func TestAdminSyncPayment_ClosedOrderPayment_NotReportedAsSuccess(t *testing.T) {
	e := newGwEnv(t)
	oid := e.newOrder("10")
	var pid int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, payment_gateway, related_type, related_id, status, created_at, updated_at)
		VALUES ($3, $1, 'pay', 10, 'alipay', 'alipay', 'order', $2, 3, NOW(), NOW()) RETURNING id`, e.tenantID, oid,
		fmt.Sprintf("GWCLOSED%d", oid)).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	_, rc := Get().AdminSyncPayment(e.ctx, app.NewContext(1), &payment.AdminSyncPaymentReq{Id: pid})
	if code.IsSuccess(rc) || e.paymentStatus(fmt.Sprintf("GWCLOSED%d", oid)) != 3 {
		t.Fatalf("查不了单不能回成功、单子不动：code=%d status=%d", rc, e.paymentStatus(fmt.Sprintf("GWCLOSED%d", oid)))
	}
}
