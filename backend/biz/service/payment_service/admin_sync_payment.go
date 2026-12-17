package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminSyncPayment 向网关主动查单并补记支付结果——异步回调丢失/处理失败时的对账兜底。
// 处理 pending(status=0) 的网关支付，以及被超时关掉的在线充值单（status=3，type=recharge：
// 回调路径同样会把它当待支付入账）；网关侧已成功则走与回调完全相同的入账链路。
//
// 其余终态不补单，也不回「支付操作成功」（cr-1210 pay-03：原来一律回成功，管理员以为补上了）：
// 已成功回「已确认，未重复入账」，失败 / 已关闭的订单支付单回「支付状态异常」。
func (s *PaymentService) AdminSyncPayment(ctx context.Context, c *app.RequestContext, req *payment.AdminSyncPaymentReq) (*payment.CommonResp, int) {
	resp := &payment.CommonResp{}

	var paymentNo, method, payType string
	var status int16
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT payment_no, payment_method, status, COALESCE(type, '') FROM payments WHERE id = $1`, req.Id)
	if err := row.Scan(&paymentNo, &method, &status, &payType); err != nil {
		return resp, code.PaymentModNotFound
	}
	closedRecharge := status == paymentStatusClosed && payType == "recharge"
	switch {
	case status == 1:
		return resp, code.PaymentModAlreadyConfirmed
	case status != paymentStatusPending && !closedRecharge:
		// 失败 / 已关闭的订单支付单：不补单
		hlog.CtxInfof(ctx, "AdminSyncPayment: %s status=%d type=%s 不补单", paymentNo, status, payType)
		return resp, code.PaymentModInvalidStatus
	}

	// 走支付插件查单（余额支付无回调，不在此列）
	pp, ok := globals.PaymentPluginForSettle(method)
	if !ok {
		return resp, code.InvalidGatewayCallback
	}
	res, err := pp.Query(ctx, paymentNo)
	if err != nil {
		hlog.CtxErrorf(ctx, "AdminSyncPayment: query %s via %s failed: %v", paymentNo, method, err)
		return resp, code.InvalidGatewayCallback
	}
	if !res.Paid {
		if closedRecharge {
			hlog.CtxInfof(ctx, "AdminSyncPayment: %s（已关闭的充值单）网关也没付，不补单", paymentNo)
			return resp, code.PaymentNotPaid
		}
		hlog.CtxInfof(ctx, "AdminSyncPayment: %s not paid at gateway, keep pending", paymentNo)
		return resp, code.PaymentModSuccess
	}
	if !handleGatewayPaid(ctx, method, paymentNo, res.GatewayTradeNo, res.TotalAmount) {
		return resp, code.PaymentModUpdateFailed
	}
	hlog.CtxInfof(ctx, "AdminSyncPayment: %s reconciled as paid, trade_no=%s amount=%s", paymentNo, res.GatewayTradeNo, res.TotalAmount)
	return resp, code.PaymentModSuccess
}
