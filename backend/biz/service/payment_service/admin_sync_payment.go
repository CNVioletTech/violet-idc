package payment_service

import (
	"context"
	"errors"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminSyncPayment 向网关主动查单并补记支付结果——异步回调丢失/处理失败时的对账兜底。
// 处理 pending(status=0) 的网关支付、被超时关掉的在线充值单（status=3，type=recharge：
// 回调路径同样会把它当待支付入账），以及已关闭的订单支付单（不论为什么关的，2.6.3.1 复核 P2-1：
// 回调路径对它照收、由 ApplyGatewayMoneyTx 定算不算进订单）；网关侧已成功则走与回调完全相同的入账链路。
// 原来只认「换渠道时关掉的」，订单付清后被关掉的单其实也付了、回调又丢了，补单补不进来，这笔钱谁也看不见。
//
// 其余终态不补单，也不回「支付操作成功」（cr-1210 pay-03：原来一律回成功，管理员以为补上了）：
// 已成功回「已确认，未重复入账」，失败的单回「支付状态异常」。
// 网关也没付（含网关说没有这笔交易）回「支付尚未完成」（2.6.3.1 A3，原来回 60800「支付操作成功」）。
// 插件不支持查单（外部插件没声明 query）回「调用支付网关失败」并说明查不了，让管理员去渠道后台核对后「确认收款」
// （复核 P2-2：原来回「支付尚未完成」，管理员以为客户没付）。
func (s *PaymentService) AdminSyncPayment(ctx context.Context, c *app.RequestContext, req *payment.AdminSyncPaymentReq) (*payment.CommonResp, int) {
	resp := &payment.CommonResp{}

	var paymentNo, method, payType, relatedType string
	var status int16
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT payment_no, payment_method, status, COALESCE(type, ''), COALESCE(related_type, '')
		 FROM payments WHERE id = $1`, req.Id)
	if err := row.Scan(&paymentNo, &method, &status, &payType, &relatedType); err != nil {
		return resp, code.PaymentModNotFound
	}
	closedRecharge := status == paymentStatusClosed && payType == "recharge"
	closedOrder := status == paymentStatusClosed && relatedType == "order"
	switch {
	case status == 1:
		return resp, code.PaymentModAlreadyConfirmed
	case status != paymentStatusPending && !closedRecharge && !closedOrder:
		// 失败的单、别的类型关掉的单：不补单
		hlog.CtxInfof(ctx, "AdminSyncPayment: %s status=%d type=%s 不补单", paymentNo, status, payType)
		return resp, code.PaymentModInvalidStatus
	}

	// 走支付插件查单（余额支付无回调，不在此列）
	pp, ok := globals.PaymentPluginForSettle(method)
	if !ok {
		return resp, code.InvalidGatewayCallback
	}
	if qc, ok := pp.(plugin.QueryCapability); ok && !qc.CanQuery() {
		hlog.CtxInfof(ctx, "AdminSyncPayment: %s 的插件 %s 不支持查单", paymentNo, method)
		if c != nil {
			utils.ErrorDetail(ctx, c, code.PaymentGatewayCallFailed, msgPluginCannotQuery)
			c.Abort()
		}
		return resp, code.PaymentGatewayCallFailed
	}
	res, err := pp.Query(ctx, paymentNo)
	if errors.Is(err, plugin.ErrTradeNotExist) {
		res, err = &plugin.PaymentQueryResult{Paid: false}, nil // 网关明说没有这笔交易 = 没付
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "AdminSyncPayment: query %s via %s failed: %v", paymentNo, method, err)
		return resp, code.InvalidGatewayCallback
	}
	if res == nil || !res.Paid {
		hlog.CtxInfof(ctx, "AdminSyncPayment: %s status=%d 网关也没付，不补单", paymentNo, status)
		return resp, code.PaymentNotPaid
	}
	if !handleGatewayPaid(ctx, method, paymentNo, res.GatewayTradeNo, res.TotalAmount) {
		return resp, code.PaymentModUpdateFailed
	}
	hlog.CtxInfof(ctx, "AdminSyncPayment: %s reconciled as paid, trade_no=%s amount=%s", paymentNo, res.GatewayTradeNo, res.TotalAmount)
	return resp, code.PaymentModSuccess
}

// msgPluginCannotQuery 插件不支持查单时补单回给管理员的话。
const msgPluginCannotQuery = "这个支付插件不支持查单，补不了单。请到支付渠道后台按支付单号核对，确实到账了就在「支付记录」里对这张单点「确认收款」"
