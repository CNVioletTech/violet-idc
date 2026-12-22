package payment_service

import (
	"strconv"

	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/shopspring/decimal"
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
//  3. 订单状态置「已退款」，并对该订单已开通的服务实例派发终止。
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

	applyRefundSideEffects(ctx, req.GetId())
	writeDuplicateRefundApproveAudit(ctx, c, req.GetId(), operatorID)

	resp.Code = int32(code.RefundSuccess)
	resp.Msg = "退款已通过"
	return resp, code.RefundSuccess
}

// refundContext 退款审批成功后联动所需的上下文。
type refundContext struct {
	tenantID    int64
	orderID     int64
	invoiceID   int64  // 账单支付的退款（payments.related_type='invoice'）
	refundAmt   string // 本次退款额
	payAmt      string // 原支付单金额（按比例冲减佣金的分母）
	refundedAll bool   // 该支付单累计成功退款额 >= 支付额（全额退款）
	provisioned bool   // 订单是否已开通（orders.extra.provisioned_at 非空）
	// duplicate 退的是一笔重复收款（支付单标了 extra.duplicate_of：订单早被别的单付清，这笔没算进订单，2.6.3.1）
	duplicate bool
}

// applyRefundSideEffects 执行退款成功后的全部账实联动。
func applyRefundSideEffects(ctx context.Context, refundID int64) {
	rc, ok := loadRefundContext(ctx, refundID)
	if !ok {
		return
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
		return
	}

	// 只有订单退款才有后续联动。充值单退款（related_type='asset_account'）在这里
	// 就结束：钱原路退回余额，既没有订单可翻状态，也没有实例要释放。
	if rc.orderID <= 0 {
		return
	}

	// 退的是重复收款的那一笔：这笔钱从来没算进订单（没累计会员消费、没记佣），订单靠别的支付单付清、照常在用。
	// 只退钱，不冲会员累计、不冲佣金、不把订单置已退款、不停机——否则管理员按提醒给客户退多收的那笔，
	// 客户的机器反被终止了。
	if rc.duplicate {
		hlog.CtxInfof(ctx, "refund %d: 退的是订单 %d 的重复收款，只退钱，订单和机器不动", refundID, rc.orderID)
		return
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

	// 2) 佣金冲回：按**本次实退占原支付额的比例**冲减，未结算的扣待结算额、
	//    已结算的负向冲回余额（有下限，见 referral_service）。
	//
	//    这行必须留在 refundedAll 守卫之前：部分退款也要按比例冲回。
	//    以前它虽然也在守卫之前，但 ReverseByOrder 没有金额参数、一律冲整笔——
	//    退 1 元把 10 元佣金整个扣走，推广人余额直接被打成负数。
	if ratio := refundRatio(rc); ratio.IsPositive() {
		reverseReferralByOrderRatio(ctx, rc.orderID,
			"退款单 "+strconv.FormatInt(refundID, 10), ratio)
	}

	// 部分退款不动订单状态、也不释放资源：客户还在用剩下的那部分。
	if !rc.refundedAll {
		return
	}

	// 3) 订单置「已退款」。条件带 status = 1（已支付），重复审批/并发只翻一次。
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE orders SET status = $2, updated_at = NOW() WHERE id = $1 AND status = 1`,
		rc.orderID, orderStatusRefunded)
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] refund %d: 订单 %d 置已退款失败: %v", refundID, rc.orderID, err)
	} else if tag.RowsAffected() == 1 {
		hlog.CtxInfof(ctx, "refund %d: 订单 %d 已置为已退款", refundID, rc.orderID)
	}

	// 4) 已开通的订单：释放资源。全额退款却让机器继续跑，等于白送一台机器
	//    （余额买 VPS → 拿到资源 → 申请退款 → 钱回余额、VPS 继续跑）。
	if !rc.provisioned {
		return
	}
	terminateOrderInstances(ctx, refundID, rc.orderID)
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
	rc.payAmt = payAmount
	rc.refundedAll = money.Cmp(refunded, payAmount) >= 0
	if relType == string(repo.TxRelatedInvoice) && relID > 0 {
		rc.invoiceID = relID
		return rc, true
	}
	if relType != string(repo.TxRelatedOrder) || relID <= 0 {
		// 充值单：没有订单也没有账单可联动
		return rc, true
	}
	rc.orderID = relID

	var provisionedAt *string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT extra->>'provisioned_at' FROM orders WHERE id = $1`, rc.orderID).Scan(&provisionedAt); err != nil {
		hlog.CtxErrorf(ctx, "refund %d: 读取订单 %d 开通标记失败: %v", refundID, rc.orderID, err)
		return rc, true
	}
	rc.provisioned = provisionedAt != nil && *provisionedAt != ""
	return rc, true
}

// terminateOrderInstances 对某订单开通出来的服务实例逐个终止（本地置终止 + 远端释放）。
//
// 终止而不是暂停：全额退款意味着这笔交易整个作废，暂停只是停机、资源还占着，
// 平台仍在为它付成本。远端失败不回滚本地状态——本地计费状态机优先，
// 与 DispatchProvisioner 的既有策略一致。
func terminateOrderInstances(ctx context.Context, refundID, orderID int64) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT service_instance_id FROM order_items
		WHERE order_id = $1 AND service_instance_id IS NOT NULL`, orderID)
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] refund %d: 查询订单 %d 的服务实例失败: %v", refundID, orderID, err)
		return
	}
	var siIDs []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil && id > 0 {
			siIDs = append(siIDs, id)
		}
	}
	rows.Close()

	for _, siID := range siIDs {
		si, ok := postgres.Get[entity.ServiceInstance](globals.DB.Pool, ctx,
			pgq.Select("*").From("service_instances").Where(pgq.Expr("id = ?", siID)))
		if !ok || si == nil {
			continue
		}
		// 只置 status=4，不写 deleted_at：终止是业务状态不是删除，写了软删标记
		// 实例会从租户端/后台/CRM 全部消失（2026-09-13 内测反馈）。
		tag, err := globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances
			SET status = 4, terminated_at = NOW(), termination_reason = $2,
			    updated_at = NOW()
			WHERE id = $1 AND deleted_at IS NULL AND status <> 4`, siID, "退款终止")
		if err != nil {
			hlog.CtxErrorf(ctx, "[ALERT] refund %d: 实例 %d 本地置终止失败: %v", refundID, siID, err)
			continue
		}
		if tag.RowsAffected() != 1 {
			// 已经终止过（客户退订 / 欠费终止在前）：上游释放由那次的退订负责，不重复下发
			continue
		}
		// 上游释放：失败（含渠道用不了，以前当成功）落退订任务重试约 24 小时，主机行标 terminate_failed，
		// 用尽转待人工并告警（见 SyncRemote）
		out := service_instance_service.SyncRemote(ctx, si, service_instance_service.SyncRequest{
			Verb: service_instance_service.VerbTerminate, Trigger: service_instance_service.TriggerRefund,
			Reason: "退款终止", OrderID: orderID})
		if !out.Done {
			hlog.CtxErrorf(ctx, "refund %d: 实例 %d 上游释放没当场完成，已转退订任务 #%d: %v", refundID, siID, out.TaskID, out.Err)
			continue
		}
		hlog.CtxInfof(ctx, "refund %d: 订单 %d 的实例 %d 已终止", refundID, orderID, siID)
	}
}

// refundRatio 本次退款额占原支付额的比例，用于按比例冲减佣金。
// 分母缺失/非正时返回 0（调用方跳过冲回，宁可不冲也不能按 1 冲整笔）。
func refundRatio(rc refundContext) decimal.Decimal {
	pay := money.Parse(rc.payAmt)
	if !pay.IsPositive() {
		return decimal.Zero
	}
	r := money.Parse(rc.refundAmt).Div(pay)
	if one := decimal.NewFromInt(1); r.GreaterThan(one) {
		return one
	}
	return r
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
