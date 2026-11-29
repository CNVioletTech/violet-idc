package order_service

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// PayOrderByBalanceSystem 系统任务（如域名自动续费）用租户余额付一张待支付订单。
//
// 与用户自助余额支付走同一个 payByBalance 事务（锁单复查 → 按 priority 扣各资产账户 →
// payments / asset_transactions / transaction_records → 0→1 → 券核销），付清后同样走
// afterOrderPaid（order.paid → 履约、通知、会员累计、返佣）。operator_id 留空 = 系统任务
// （finance-ledger §4）。余额不足返回 code.InsufficientBalance，订单保持待支付。
func PayOrderByBalanceSystem(ctx context.Context, orderID int64, remark string) int {
	s := Get()
	current := s.orderRepo.FindByID(ctx, orderID)
	if current == nil {
		return code.OrderNotFound
	}
	if current.Status == 1 {
		return code.OrderAlreadyPaid
	}
	if current.Status != 0 {
		return code.OrderInvalidStatus
	}
	if orderExpired(current) {
		return code.OrderExpired
	}
	amountStr := money.SubFloor0(current.PayableAmount, current.PaidAmount)
	if !money.IsPositive(amountStr) {
		return code.OrderAlreadyPaid
	}
	paymentNo := fmt.Sprintf("PAY%d", time.Now().UnixNano())
	if rc := s.payByBalance(ctx, balancePayment{
		orderID: current.Id, tenantID: current.TenantId, amount: amountStr,
		paymentNo: paymentNo, payMethod: "balance",
		couponID: int64(current.CouponId), discount: string(current.DiscountAmount),
		remark: remark,
	}); rc != code.OrderSuccess {
		return rc
	}
	s.closeOtherPendingPayments(ctx, current.Id, paymentNo)
	s.afterOrderPaid(ctx, current, "balance")
	hlog.CtxInfof(ctx, "PayOrderByBalanceSystem: order_no=%s amount=%s payment_no=%s %s",
		current.OrderNo, amountStr, paymentNo, remark)
	return code.OrderSuccess
}
