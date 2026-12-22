package payment_service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// AutoRefundResult 一次系统自动退款的结果。
type AutoRefundResult struct {
	RefundNos []string // 生成的退款单号（一笔订单分多张支付单付时会有多张）
	Amount    string   // 实际退回金额
}

// RefundOrderPartToBalance 系统自动退款：订单里某一部分履约失败（如一个域名注册失败），
// 把这部分已付的钱**退回租户余额**。
//
// 不另写记账：逐张支付单走与人工审批完全相同的 refunds → repo.AdminApproveRefund
// （余额支付按原扣款账户原路退回，保住 gift/cash 的资金性质；网关支付退成 cash），
// 再走退款联动（会员累计冲减、佣金按比例冲回、支付单全额退完时订单置已退款）。
// 记账口径见 docs/finance-ledger.md §2「退款完成·出款 / 退款回入余额」两行。
//
// 幂等：tag 写进退款原因（形如 "[domain_item:123]"），同一 tag 已有成功的退款单就直接返回，
// 不会重复退。调用方必须给每个退款对象一个唯一 tag。
//
// 分摊顺序：先退余额/内部支付的支付单，再退网关支付单（退成余额），每张最多退到它的剩余可退额。
func RefundOrderPartToBalance(ctx context.Context, orderID int64, amount, reason, tag string) (*AutoRefundResult, error) {
	want, err := money.ParseStrict(amount)
	if err != nil || !want.IsPositive() {
		return &AutoRefundResult{Amount: "0.00"}, nil
	}
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return nil, errors.New("auto refund: 缺少幂等标记 tag")
	}
	fullReason := strings.TrimSpace(reason + " " + tag)

	// 幂等：已退过（任何一张成功或待处理的退款单带着这个 tag）就不再退
	var doneNos []string
	var doneSum string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(array_agg(r.refund_no ORDER BY r.id), '{}'), COALESCE(SUM(r.amount), 0)::numeric::text
		FROM refunds r JOIN payments p ON p.id = r.payment_id
		WHERE p.related_type = 'order' AND p.related_id = $1 AND r.reason LIKE '%' || $2 AND r.status <> 4`,
		orderID, tag).Scan(&doneNos, &doneSum); err != nil {
		return nil, fmt.Errorf("auto refund: 查已有退款失败: %w", err)
	}
	if len(doneNos) > 0 {
		return &AutoRefundResult{RefundNos: doneNos, Amount: money.Normalize(doneSum)}, nil
	}

	type pay struct {
		id        int64
		method    string
		remaining decimal.Decimal
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT p.id, p.payment_method,
		       (p.amount - COALESCE((SELECT SUM(r.amount) FROM refunds r WHERE r.payment_id = p.id AND r.status <> 4), 0))::numeric::text
		FROM payments p
		WHERE p.related_type = 'order' AND p.related_id = $1 AND p.type = 'pay' AND p.status = 1
		  AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of')
		ORDER BY CASE WHEN p.payment_method IN ('balance','internal') THEN 0 ELSE 1 END, p.id`, orderID)
	if err != nil {
		return nil, fmt.Errorf("auto refund: 查支付单失败: %w", err)
	}
	var pays []pay
	for rows.Next() {
		var p pay
		var rem string
		if err := rows.Scan(&p.id, &p.method, &rem); err != nil {
			rows.Close()
			return nil, err
		}
		p.remaining = money.Parse(rem)
		if p.remaining.IsPositive() {
			pays = append(pays, p)
		}
	}
	rows.Close()

	left := want
	res := &AutoRefundResult{}
	refunded := decimal.Zero
	pr := repo.NewPaymentRepo()
	for _, p := range pays {
		if !left.IsPositive() {
			break
		}
		take := p.remaining
		if take.GreaterThan(left) {
			take = left
		}
		rf, rc := pr.CreateRefund(ctx, &repo.CreateRefundReq{
			PaymentId: p.id, RefundAmount: money.Format(take), Reason: fullReason, RefundMethod: "balance",
		})
		if rc != code.Success || rf == nil {
			return res, fmt.Errorf("auto refund: 建退款单失败 payment=%d code=%d", p.id, rc)
		}
		if rc2 := pr.AdminApproveRefund(ctx, rf.Id, 0, ""); rc2 != code.Success {
			return res, fmt.Errorf("auto refund: 退款单 %s 入账失败 code=%d", rf.RefundNo, rc2)
		}
		res.RefundNos = append(res.RefundNos, rf.RefundNo)
		refunded = refunded.Add(take)
		left = left.Sub(take)
	}
	res.Amount = money.Format(refunded)
	if refunded.IsPositive() {
		applyPartialRefundSideEffects(ctx, orderID, refunded, strings.Join(res.RefundNos, ","))
	}
	if left.IsPositive() {
		// 钱不够退：订单的可退余额不足（已被人工退过一部分）。退了多少如实返回，剩下的交人工。
		hlog.CtxErrorf(ctx, "[ALERT] auto refund: order=%d tag=%s 应退 %s 实退 %s，可退余额不足",
			orderID, tag, money.Format(want), res.Amount)
		return res, fmt.Errorf("订单可退余额不足：应退 %s，实退 %s", money.Format(want), res.Amount)
	}
	hlog.CtxInfof(ctx, "auto refund: order=%d tag=%s amount=%s refunds=%v", orderID, tag, res.Amount, res.RefundNos)
	return res, nil
}

// applyPartialRefundSideEffects 部分退款的账实联动，按**订单**口径（不是按单张支付单）：
//
//   - 会员累计消费按实退额冲减；
//   - 推广佣金按「实退 / 订单实付」的比例冲回；
//   - 整张订单的成功退款累计 ≥ 订单实付时，订单才置「已退款」。
//
// 不复用 applyRefundSideEffects：那里按单张支付单判「全额退完」，组合支付（余额 + 网关两张支付单）的订单
// 只要余额那张被退完，就会把整张订单置成已退款——而订单里别的域名 / 商品明明已经交付了。
func applyPartialRefundSideEffects(ctx context.Context, orderID int64, refunded decimal.Decimal, refundNos string) {
	var tenantID int64
	var paid, refundedAll string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT o.tenant_id, COALESCE(o.paid_amount, 0)::numeric::text,
		       COALESCE((SELECT SUM(r.amount) FROM refunds r JOIN payments p ON p.id = r.payment_id
		                 WHERE p.related_type = 'order' AND p.related_id = o.id AND r.status = $2
		                   AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of')), 0)::numeric::text
		FROM orders o WHERE o.id = $1`, orderID, refundStatusSuccessValue).Scan(&tenantID, &paid, &refundedAll); err != nil {
		hlog.CtxErrorf(ctx, "auto refund: order %d 读取联动上下文失败: %v", orderID, err)
		return
	}
	deductMemberSpent(ctx, tenantID, money.Format(refunded)) // 商业版功能，见 commercial_pro.go
	if p := money.Parse(paid); p.IsPositive() {
		ratio := refunded.Div(p)
		if one := decimal.NewFromInt(1); ratio.GreaterThan(one) {
			ratio = one
		}
		reverseReferralByOrderRatio(ctx, orderID, "自动退款 "+refundNos, ratio)
	}
	if money.Cmp(refundedAll, paid) >= 0 && money.IsPositive(paid) {
		if _, err := globals.DB.Pool.Exec(ctx,
			`UPDATE orders SET status = $2, updated_at = NOW() WHERE id = $1 AND status = 1`, orderID, orderStatusRefunded); err != nil {
			hlog.CtxErrorf(ctx, "[ALERT] auto refund: 订单 %d 置已退款失败: %v", orderID, err)
		}
	}
}
