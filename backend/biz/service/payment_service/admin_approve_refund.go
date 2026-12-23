package payment_service

import (
	"strconv"

	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	// orderStatusRefunded orders.status = 3 已退款（列注释：0待支付 1已支付 2已取消 3已退款 4已关闭）
	orderStatusRefunded = int16(3)
	// refundStatusSuccessValue refunds.status = 3 已完成（与 repo 的 refundStatusSuccess 同值）
	refundStatusSuccessValue = int16(3)
)

// AdminApproveRefund 管理端审批通过退款
//
// 流程：状态由 pending → success；
// 模拟调用支付网关；若 refund_to=balance 则增加资产账户余额并写入流水。
//
// 资金动作完成后还要做三件**联动**（此前一件都没做，退款只退钱、不动任何账实）：
//  1. 佣金冲回（早有）；
//  2. 会员累计消费冲减 + 等级重算（允许降级）；
//  3. 整张订单都退完了：订单置「已退款」，新购的机器派发终止（refund_order.go）。
//
// 三件都在退款事务**之外**、尽力而为：它们失败不该把已经退出去的钱回滚掉，
// 但每一条失败都记 ERROR，运营可据此人工补。
func (s *PaymentService) AdminApproveRefund(ctx context.Context, c *app.RequestContext, req *payment.AdminApproveRefundReq) (*payment.CommonResp, int) {
	resp := &payment.CommonResp{}
	if req.GetId() <= 0 {
		return resp, code.RefundNotFound
	}

	operatorID := utils.CurrentAdminID(c)
	c2 := s.paymentRepo.AdminApproveRefund(ctx, req.GetId(), operatorID, req.GetRemark())
	if c2 != code.Success {
		hlog.CtxErrorf(ctx, "approve refund failed: code=%d id=%d", c2, req.GetId())
		return resp, mapRepoCode(c2)
	}

	kept := applyRefundSideEffects(ctx, req.GetId())
	writeDuplicateRefundApproveAudit(ctx, c, req.GetId(), operatorID)
	notices := settleRefundNotices(ctx, utils.RequestLang(ctx, c), req.GetId(), kept)

	ret := code.RefundSuccess
	resp.Msg = "退款已通过"
	if hasNotice(notices, NoticeManualPayout) {
		ret = code.RefundManualPayout // 也是成功码，只是钱要管理员自己打
	}
	if len(notices) > 0 {
		resp.Msg += "。" + joinMessages(notices)
	}
	resp.Code = int32(ret)
	return resp, ret
}

// refundContext 退款审批成功后联动所需的上下文。
type refundContext struct {
	tenantID   int64
	orderID    int64
	invoiceID  int64  // 账单支付的退款（payments.related_type='invoice'）
	refundAmt  string // 本次退款额
	payCleared bool   // 这张支付单退完了（整张订单退没退完另算，见 refund_order.go）
	// duplicate 退的是一笔重复收款（支付单标了 extra.duplicate_of：订单早被别的单付清，这笔没算进订单，2.6.3.1）
	duplicate bool
}

// applyRefundSideEffects 执行退款成功后的全部账实联动。
// 返回还要管理员知道 / 自己处理的事（机器没终止、到期日没减……），由调用方记到退款单上。
func applyRefundSideEffects(ctx context.Context, refundID int64) []RefundNotice {
	rc, ok := loadRefundContext(ctx, refundID)
	if !ok {
		return nil
	}

	// 账单退款：回冲 invoices.paid_amount。
	//
	// 不回冲的后果有两条，都是资损：开票金额取 invoices.paid_amount，
	// 退过款的账单还能开出全额发票（虚开）；而账单在库里仍是 status=1 已支付，
	// 与实际收款对不上。
	//
	// 回冲后把账单置**作废(3)**而不是退回待支付(0)：账单支付走的是余额，
	// 退款也退回余额，一旦置回待支付，invoice_auto_pay 下一轮就会拿刚退回去的
	// 余额把这张账单再扣一遍——退款等于没退。作废同时也让催缴不再骚扰客户。
	// 剩余未退部分若要继续收，由运营重开一张账单。
	if rc.invoiceID > 0 {
		reverseInvoicePaid(ctx, refundID, rc.invoiceID, rc.refundAmt)
		return nil
	}

	// 只有订单退款才有后续联动。充值单退款（related_type='asset_account'）在这里
	// 就结束：钱原路退回余额，既没有订单可翻状态，也没有实例要释放。
	if rc.orderID <= 0 {
		return nil
	}

	// 退的是重复收款的那一笔：这笔钱从来没算进订单（没累计会员消费、没记佣），订单靠别的支付单付清、照常在用。
	// 只退钱，不冲会员累计、不冲佣金、不把订单置已退款、不停机——否则管理员按提醒给客户退多收的那笔，
	// 客户的机器反被终止了。
	if rc.duplicate {
		hlog.CtxInfof(ctx, "refund %d: 退的是订单 %d 的重复收款，只退钱，订单和机器不动", refundID, rc.orderID)
		return nil
	}

	// 1) 会员累计消费冲减 + 等级重算（允许降级）。
	//    退款额按实际退的钱冲减，部分退款也要冲；否则「下单→退款」可以把等级刷上去后永不回落。
	//
	//    **只对订单退款冲减**。会员累计消费只在订单支付成功时累加
	//    （membership_service.AccrueSpent 挂在 pay_order / CompleteGatewayPayment 上），
	//    充值从来不计入。此前这行排在 orderID 守卫之前，于是充值单退款也照冲一遍：
	//    充 1000 元（累计消费不动）→ 退 1000 元（累计消费 -1000）→ 等级被无中生有地
	//    压下去，反复几次能把一个正常消费的客户刷成最低等级。
	deductMemberSpent(ctx, rc.tenantID, rc.refundAmt) // 商业版功能，见 commercial_pro.go

	// 2) 订单和机器：整张订单都退完了才置「已退款」、终止新购的机器（规矩见 refund_order.go）。
	p := settleOrderRefund(ctx, rc.orderID, "refund "+strconv.FormatInt(refundID, 10), false)
	if p == nil {
		return nil
	}

	// 3) 佣金冲回：按**本次实退占整张订单实付的比例**冲减，未结算的扣待结算额、
	//    已结算的负向冲回余额（有下限，见 referral_service）。部分退款也要按比例冲回。
	//    分母是整张订单，不是这一张支付单：组合支付只退其中一笔时，按支付单算会把整笔佣金冲掉。
	if ratio := p.ratio(money.Parse(rc.refundAmt)); ratio.IsPositive() {
		reverseReferralByOrderRatio(ctx, rc.orderID,
			"退款单 "+strconv.FormatInt(refundID, 10), ratio)
	}
	if !p.full && rc.payCleared {
		return []RefundNotice{p.partialNotice()}
	}
	return p.notices
}

// loadRefundContext 读取联动所需的订单/支付信息。
func loadRefundContext(ctx context.Context, refundID int64) (refundContext, bool) {
	var (
		rc        refundContext
		payAmount string
		refunded  string
		relType   string
		relID     int64
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT r.tenant_id,
		       r.amount::numeric::text,
		       p.amount::numeric::text,
		       COALESCE(p.related_type, ''),
		       COALESCE(p.related_id, 0),
		       COALESCE((SELECT SUM(r2.amount) FROM refunds r2
		                 WHERE r2.payment_id = r.payment_id AND r2.status = $2), 0)::numeric::text,
		       COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of'
		FROM refunds r JOIN payments p ON p.id = r.payment_id
		WHERE r.id = $1`, refundID, refundStatusSuccessValue).
		Scan(&rc.tenantID, &rc.refundAmt, &payAmount, &relType, &relID, &refunded, &rc.duplicate)
	if err != nil {
		hlog.CtxErrorf(ctx, "refund %d: 加载联动上下文失败: %v", refundID, err)
		return rc, false
	}
	rc.payCleared = money.Cmp(refunded, payAmount) >= 0
	if relType == string(repo.TxRelatedInvoice) && relID > 0 {
		rc.invoiceID = relID
		return rc, true
	}
	if relType != string(repo.TxRelatedOrder) || relID <= 0 {
		// 充值单：没有订单也没有账单可联动
		return rc, true
	}
	rc.orderID = relID
	return rc, true
}

// reverseInvoicePaid 账单退款回冲：paid_amount 减去实退额并作废账单。
//
// 条件带 paid_amount >= 退款额：重复审批/并发只回冲一次，也不会把 paid_amount
// 冲成负数。失败只记 ERROR 不回滚——钱已经退出去了，账单侧由运营补。
func reverseInvoicePaid(ctx context.Context, refundID, invoiceID int64, amount string) {
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE invoices
		SET paid_amount = paid_amount - $2::numeric,
		    status = $3,
		    remark = COALESCE(remark, '') || $4,
		    updated_at = NOW()
		WHERE id = $1 AND paid_amount >= $2::numeric AND status <> $3`,
		invoiceID, money.Normalize(amount), int16(repo.InvoiceStatusVoid),
		"[退款单 "+strconv.FormatInt(refundID, 10)+" 退回 "+money.Normalize(amount)+"，账单作废]")
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] refund %d: 账单 %d 回冲 paid_amount 失败: %v", refundID, invoiceID, err)
		return
	}
	if tag.RowsAffected() == 1 {
		hlog.CtxInfof(ctx, "refund %d: 账单 %d 已回冲 %s 并作废", refundID, invoiceID, money.Normalize(amount))
	} else {
		hlog.CtxWarnf(ctx, "[ALERT] refund %d: 账单 %d 未回冲（已作废或 paid_amount 不足）", refundID, invoiceID)
	}
}
