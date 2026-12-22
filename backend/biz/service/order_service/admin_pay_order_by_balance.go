package order_service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminPayOrderByBalance 管理端用租户余额为待支付订单扣款。
//
// 租户从订单取，不看请求身份；扣款走与用户自助完全相同的 payByBalance 事务
// （锁订单行复查状态 → 按 priority 扣各资产账户 → payments / asset_transactions /
// transaction_records → status 0→1 → 券核销），只多两样留痕：
// operator_id 记管理员（finance-ledger §4），payments.remark / admin_notes 写「管理员余额扣款」。
// 付清后与用户端一样走 afterOrderPaid：order.paid 事件触发开通、通知、会员累计、返佣。
//
// 余额不足返回 code.InsufficientBalance；组合支付已抵扣过一部分的单只扣剩余差额。
func (s *OrderService) AdminPayOrderByBalance(ctx context.Context, c *app.RequestContext, req *order.AdminPayOrderByBalanceReq) (*order.OrderInfo, int) {
	current := s.orderRepo.FindByID(ctx, req.GetId())
	if current == nil {
		return nil, code.OrderNotFound
	}
	if current.Status == 1 {
		return nil, code.OrderAlreadyPaid
	}
	if current.Status != 0 {
		return nil, code.OrderInvalidStatus
	}
	if orderExpired(current) {
		return nil, code.OrderExpired
	}

	adminID, label := adminActor(c)
	remark := strings.TrimSpace(req.GetRemark())
	note := fmt.Sprintf("[%s] 管理员 %s 余额扣款", nowFunc().Format("2006-01-02 15:04:05"), label)
	if remark != "" {
		note += "：" + remark
	}

	amountStr := money.SubFloor0(current.PayableAmount, current.PaidAmount)
	if !money.IsPositive(amountStr) {
		if !money.IsPositive(string(current.PayableAmount)) {
			// 0 元单（全免券 / 成交价改成 0）：没有钱可扣，直接置已支付并开通
			if _, rc := s.completeZeroPayableOrder(ctx, current, &order.PayOrderResp{}); rc != code.OrderSuccess {
				return nil, rc
			}
			appendAdminNotes(ctx, current.Id, note+"（应付 0 元，直接置已支付）")
			return s.adminOrderInfo(ctx, current.Id), code.OrderSuccess
		}
		return nil, code.OrderAlreadyPaid
	}

	// 客户在别的渠道上还开着待支付单：扣款以后会把它关掉，先问它的网关（2.6.3.1 A1）。
	// 已付就当场入账、不扣余额（回订单已支付）；查不清不扣，回 code.OrderPrevPaymentPending。
	if rc, blocked := s.otherChannelBlocks(ctx, current.Id); blocked {
		hlog.CtxWarnf(ctx, "AdminPayOrderByBalance: admin=%d order_no=%s 别的渠道的待支付单没问清 / 已付，不扣款 code=%d", adminID, current.OrderNo, rc)
		return nil, rc
	}

	paymentNo := fmt.Sprintf("PAY%d", time.Now().UnixNano())
	payRemark := "管理员余额扣款 " + label
	if remark != "" {
		payRemark += "：" + remark
	}
	// 扣多少以锁内还差的为准：和上面读到的不一样（客户刚在别的页面冻了余额、订单被改价）就不扣，回「金额变了、请刷新」（第二轮复核 P1-3）
	if rc, changed := s.payByBalance(ctx, balancePayment{
		orderID: current.Id, tenantID: current.TenantId, amount: amountStr,
		paymentNo: paymentNo, payMethod: "balance",
		couponID: int64(current.CouponId), discount: string(current.DiscountAmount),
		operatorID: adminID, remark: payRemark,
	}); rc != code.OrderSuccess {
		hlog.CtxWarnf(ctx, "AdminPayOrderByBalance: admin=%d order_no=%s code=%d", adminID, current.OrderNo, rc)
		if changed {
			return nil, respondAmountChanged(ctx, c)
		}
		return nil, rc
	}
	// 组合支付先抵扣后又由后台付清：给差额开的网关单还挂着，关掉，否则同一单收两次（关之前上面已经问过网关）
	s.closeOtherPendingPayments(ctx, current.Id, paymentNo)
	s.afterOrderPaid(ctx, current, "balance")
	appendAdminNotes(ctx, current.Id, note+" "+amountStr)
	hlog.CtxInfof(ctx, "AdminPayOrderByBalance: admin=%d order_no=%s amount=%s payment_no=%s",
		adminID, current.OrderNo, amountStr, paymentNo)
	return s.adminOrderInfo(ctx, current.Id), code.OrderSuccess
}
