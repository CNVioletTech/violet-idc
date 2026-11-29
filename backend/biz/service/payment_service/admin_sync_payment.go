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
// 仅处理 pending(status=0) 的网关支付；网关侧已成功则走与回调完全相同的入账链路。
func (s *PaymentService) AdminSyncPayment(ctx context.Context, c *app.RequestContext, req *payment.AdminSyncPaymentReq) (*payment.CommonResp, int) {
	resp := &payment.CommonResp{}

	var paymentNo, method string
	var status int16
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT payment_no, payment_method, status FROM payments WHERE id = $1`, req.Id)
	if err := row.Scan(&paymentNo, &method, &status); err != nil {
		return resp, code.PaymentModNotFound
	}
	if status != 0 {
		// 已终态（成功/失败/关闭）无需补单
		return resp, code.PaymentModSuccess
	}

	// 走支付插件查单（余额支付无回调，不在此列）
	pp, ok := globals.PaymentPluginFor(method)
	if !ok {
		return resp, code.InvalidGatewayCallback
	}
	res, err := pp.Query(ctx, paymentNo)
	if err != nil {
		hlog.CtxErrorf(ctx, "AdminSyncPayment: query %s via %s failed: %v", paymentNo, method, err)
		return resp, code.InvalidGatewayCallback
	}
	if !res.Paid {
		hlog.CtxInfof(ctx, "AdminSyncPayment: %s not paid at gateway, keep pending", paymentNo)
		return resp, code.PaymentModSuccess
	}
	if !handleGatewayPaid(ctx, method, paymentNo, res.GatewayTradeNo, res.TotalAmount) {
		return resp, code.PaymentModUpdateFailed
	}
	hlog.CtxInfof(ctx, "AdminSyncPayment: %s reconciled as paid, trade_no=%s amount=%s", paymentNo, res.GatewayTradeNo, res.TotalAmount)
	return resp, code.PaymentModSuccess
}
