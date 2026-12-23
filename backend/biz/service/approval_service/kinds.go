package approval_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// offlineMethods 「线下入款」这一类收的支付渠道：对公转账、USDT（没有网关回调、要财务确认到账的）。
// 支付宝 / 微信等网关渠道的待支付单不在审批中心里，原「确认收款」接口对它们照旧不经过审批流。
const offlineMethodsSQL = "('offline', 'usdt')"

// offlineSelect 「线下入款」一类的统一列（范围和列表共用，只差 FROM / WHERE）。
const offlineSelect = `SELECT 'offline_payment'::text AS biz_type, p.id AS biz_id, p.payment_no::text AS biz_no, p.tenant_id,
		        p.amount::numeric::text AS amount, p.status::int AS raw_status,
		        CASE WHEN p.status = 0 THEN 'pending' WHEN p.status IN (1, 4) THEN 'approved'
		             WHEN EXISTS (SELECT 1 FROM approval_progress ap WHERE ap.biz_type = 'offline_payment'
		                            AND ap.biz_id = p.id AND ap.status = 'rejected') THEN 'rejected'
		             ELSE 'closed' END AS status,
		        p.created_at,
		        (CASE WHEN p.type = 'recharge' THEN '线下充值' WHEN p.related_type = 'order' THEN '订单付款'
		              WHEN p.related_type = 'invoice' THEN '账单付款' ELSE '线下付款' END
		         || ' · ' || CASE p.payment_method WHEN 'offline' THEN '对公转账' WHEN 'usdt' THEN 'USDT'
		                      WHEN 'alipay' THEN '支付宝' WHEN 'wechat' THEN '微信' WHEN 'epay' THEN '易支付'
		                      WHEN 'balance' THEN '余额' ELSE p.payment_method END)::text AS summary`

func init() {
	register(&Kind{
		Type: TypeRefund, Title: "退款", Capability: edition.FinanceApprovalRefund,
		ViewAuthority:    "admin:refunds:get",
		ApproveAuthority: "admin:refunds::approve:post",
		RejectAuthority:  "admin:refunds::reject:post",
		listSQL: `SELECT 'refund'::text AS biz_type, r.id AS biz_id, r.refund_no::text AS biz_no, r.tenant_id,
		        r.amount::numeric::text AS amount, r.status::int AS raw_status,
		        CASE WHEN r.status IN (0, 1, 2) THEN 'pending' WHEN r.status = 3 THEN 'approved'
		             WHEN r.status = 4 THEN 'rejected' ELSE 'closed' END AS status,
		        r.created_at, ('退款原因：' || COALESCE(NULLIF(r.reason, ''), '未填写'))::text AS summary
		   FROM refunds r`,
		detail: func(ctx context.Context, id int64) (map[string]any, error) {
			return readDetail(ctx, `
				SELECT jsonb_build_object(
				  'refund_no', r.refund_no, 'payment_id', r.payment_id, 'order_id', COALESCE(r.order_id, 0),
				  'amount', r.amount::numeric::text, 'reason', COALESCE(r.reason, ''), 'status', r.status,
				  'remark', COALESCE(r.remark, ''), 'gateway_refund_id', COALESCE(r.gateway_refund_id, ''),
				  'approved_by', COALESCE(r.approved_by, 0), 'approved_at', `+sqlTime("r.approved_at")+`,
				  'completed_at', `+sqlTime("r.completed_at")+`, 'created_at', `+sqlTime("r.created_at")+`,
				  'payment_no', COALESCE(p.payment_no, ''), 'payment_method', COALESCE(p.payment_method, ''),
				  'payment_type', COALESCE(p.type, ''), 'payment_amount', COALESCE(p.amount::numeric::text, ''),
				  'payment_related_type', COALESCE(p.related_type, ''), 'payment_related_id', COALESCE(p.related_id, 0),
				  -- 客户选的退款方式（original / balance），口径同退款列表的 refund_method（payment_service.refundMethodFromRow）：
				  -- 申请时另存的 extra.refund_method；没有的老单，还没处理（0 待审 / 1 已批准 / 2 处理中）时 remark 里就是它，
				  -- 处理过的老单已被审批备注盖掉，给空串（页面显示「—」）
				  'refund_method', COALESCE(NULLIF(r.extra->>'refund_method', ''),
				                            CASE WHEN r.status IN (0, 1, 2) AND r.remark IN ('original', 'balance') THEN r.remark END, ''),
				  -- 后台「退回多收的钱」代客户发起的退款单：发起的管理员 id 和用户名（客户自己申请的是 0 / 空串，2.6.3.1）
				  'initiated_by_admin', COALESCE((r.extra->>'initiated_by_admin')::bigint, 0),
				  'initiated_by_admin_name', COALESCE((SELECT a.username FROM admins a WHERE a.id = (r.extra->>'initiated_by_admin')::bigint), ''))::text
				FROM refunds r LEFT JOIN payments p ON p.id = r.payment_id WHERE r.id = $1`, id)
		},
		notices: payment_service.RefundNotices,
		execApprove: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			// 这一步的意见只进审批记录，不当备注传给原逻辑：refunds.remark 客户端能看到（复查建议 3）
			req := &payment.AdminApproveRefundReq{Id: id}
			// 与原接口同一个入口：资金动作 + 退款后的账实联动（佣金冲回、会员累计、订单与实例、账单回冲）
			_, ret := payment_service.Get().AdminApproveRefund(ctx, c, req)
			return failUnless(ret)
		},
		execReject: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			_, ret := payment_service.Get().AdminRejectRefund(ctx, c, &payment.AdminRejectRefundReq{Id: id, RejectReason: in.Comment})
			return failUnless(ret)
		},
	})

	register(&Kind{
		Type: TypeWithdrawal, Title: "提现", Capability: edition.FinanceApprovalWithdrawal,
		ViewAuthority:    "admin:withdrawals:get",
		ApproveAuthority: "admin:withdrawals::approve:post",
		RejectAuthority:  "admin:withdrawals::reject:post",
		FinalFields:      []string{"payout_ref"},
		listSQL: `SELECT 'withdrawal'::text AS biz_type, w.id AS biz_id, w.withdraw_no::text AS biz_no, w.tenant_id,
		        w.amount::numeric::text AS amount, w.status::int AS raw_status,
		        CASE w.status WHEN 0 THEN 'pending' WHEN 1 THEN 'approved' WHEN 2 THEN 'rejected' ELSE 'closed' END AS status,
		        w.created_at,
		        ('提现到' || CASE w.method WHEN 'alipay' THEN '支付宝' WHEN 'wechat' THEN '微信' WHEN 'bank' THEN '银行卡'
		                                   ELSE COALESCE(NULLIF(w.method, ''), '其他方式') END
		         || CASE WHEN COALESCE(w.account_holder, '') <> '' THEN ' · ' || w.account_holder ELSE '' END)::text AS summary
		   FROM withdrawals w`,
		detail: func(ctx context.Context, id int64) (map[string]any, error) {
			return readDetail(ctx, `
				SELECT jsonb_build_object(
				  'withdraw_no', w.withdraw_no, 'asset_account_id', w.asset_account_id,
				  'account_type', COALESCE(a.type, ''), 'account_name', COALESCE(a.name, ''),
				  'amount', w.amount::numeric::text, 'method', COALESCE(w.method, ''),
				  'account_holder', COALESCE(w.account_holder, ''), 'account_no', COALESCE(w.account_no, ''),
				  'status', w.status, 'remark', COALESCE(w.remark, ''), 'approved_by', COALESCE(w.approved_by, 0),
				  'approved_at', `+sqlTime("w.approved_at")+`, 'review_note', COALESCE(w.review_note, ''),
				  'payout_ref', COALESCE(w.payout_ref, ''), 'created_at', `+sqlTime("w.created_at")+`)::text
				FROM withdrawals w LEFT JOIN asset_accounts a ON a.id = w.asset_account_id WHERE w.id = $1`, id)
		},
		// 与原接口（biz/handler/withdrawal）同一组仓储函数、同样的参数
		execApprove: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			// 意见只进审批记录：review_note 客户端能看到（驳回时它是驳回原因，那是要给客户看的）
			return failUnless(repo.AdminApproveWithdrawal(ctx, id, utils.CurrentAdminID(c), in.PayoutRef, ""))
		},
		execReject: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			return failUnless(repo.AdminRejectWithdrawal(ctx, id, utils.CurrentAdminID(c), in.Comment))
		},
	})

	register(&Kind{
		Type: TypeOfflinePayment, Title: "线下入款", Capability: edition.FinanceApprovalOffline,
		ViewAuthority:    "admin:payments:get",
		ApproveAuthority: "admin:payments::confirm:post",
		// 驳回没有对应的原接口（原来只有「确认收款」）：步骤没配角色时，能确认收款的人也能驳回
		RejectAuthority: "admin:payments::confirm:post",
		FinalFields:     []string{"trade_no"},
		// 范围：人工确认收款没有渠道之分——任何一张待支付单被管理员确认到账，都走这一条审批流、都留记录
		// （复查问题 1：以前只认对公转账 / USDT，支付宝、微信、易支付的待支付单能被原「确认收款」接口一个人确认）。
		// 列表默认只列对公转账 / USDT，其他渠道的单子开始审（有了审批进度）以后才出现在列表里，免得
		// 客户点了支付宝没付的单子把列表淹掉。
		scopeSQL: offlineSelect + ` FROM payments p`,
		listSQL: offlineSelect + ` FROM payments p WHERE p.payment_method IN ` + offlineMethodsSQL + `
		      OR EXISTS (SELECT 1 FROM approval_progress ap2 WHERE ap2.biz_type = 'offline_payment' AND ap2.biz_id = p.id)`,
		detail: func(ctx context.Context, id int64) (map[string]any, error) {
			return readDetail(ctx, `
				SELECT jsonb_build_object(
				  'payment_no', p.payment_no, 'type', COALESCE(p.type, ''), 'payment_method', p.payment_method,
				  'amount', p.amount::numeric::text, 'currency', COALESCE(p.currency, ''),
				  'foreign_amount', COALESCE(p.foreign_amount::numeric::text, ''),
				  'related_type', COALESCE(p.related_type, ''), 'related_id', COALESCE(p.related_id, 0),
				  'order_no', COALESCE(o.order_no, ''), 'status', p.status, 'remark', COALESCE(p.remark, ''),
				  'gateway_transaction_id', COALESCE(p.gateway_transaction_id, ''),
				  'voucher_url', COALESCE(p.callback_data->>'voucher_url', ''),
				  'voucher_note', COALESCE(p.callback_data->>'note', ''),
				  'paid_at', `+sqlTime("p.paid_at")+`, 'created_at', `+sqlTime("p.created_at")+`)::text
				FROM payments p
				LEFT JOIN orders o ON p.related_type = 'order' AND o.id = p.related_id
				WHERE p.id = $1`, id)
		},
		// 与「确认收款」（POST /admin/payments/:id/confirm）同一段：以本地金额入账、复用网关回调的入账 / 开通链路
		execApprove: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			// 意见只进审批记录；操作人传 0，不往客户能看到的 payments.remark 里写「（操作人 N）」，谁确认的看审批记录
			ret := payment_service.ConfirmPaymentReceived(ctx, id, 0, in.TradeNo, "")
			if ret == code.PaymentModAlreadyConfirmed {
				// 已经到账（并发确认 / USDT 监听先一步回调）：没有重复入账，但这一步什么也没做
				return fail(code.ApprovalNotPending)
			}
			return failUnless(ret)
		},
		// 只有对公转账 / USDT 的待支付单能驳回（复查第二轮建议修第 2 条）。其他渠道（支付宝、微信、易支付……）
		// 的待支付单在审批中心只能「通过」（人工确认收款）：驳回会把客户正在网关付的单子关掉，客户随后付成功了，
		// 订单付款单的已支付回调会被拒（handleGatewayPaid：已关闭的订单付款单不入账），钱在网关、订单没付，
		// 只能人工退款。网关单没人确认收款时由网关回调或超时关闭自己了结，用不着驳回。
		rejectableSQL: `SELECT id FROM payments WHERE id = ANY($1) AND payment_method IN ` + offlineMethodsSQL,
		rejectNote:    "只有对公转账、USDT 的待支付单能驳回；其他渠道的付款单在审批中心只能确认收款，客户仍可以在网关继续付款",
		// 驳回 = 关闭这张待支付单（与网关支付单超时关闭同一句状态变更，见 order_service.ClosePendingPayment）。
		// 钱没到账，余额、流水都不动；挂订单的，订单仍是待支付，客户可以重新发起付款，到期照常取消。
		execReject: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			// 备注里只写驳回原因、不写操作人：客户端支付记录接口会把 remark 原样返回。
			// 谁驳回的看审批记录（approval_records）。原因本身另存一份给 reject_reason 字段用。
			closed, err := order_service.ClosePendingPayment(ctx, id, "[线下入款驳回："+in.Comment+"]", in.Comment)
			if err != nil {
				hlog.CtxErrorf(ctx, "approval: 关闭线下支付单 %d 失败: %v", id, err)
				return fail(code.ApprovalSaveFailed)
			}
			if !closed {
				// 等锁期间已经到账（USDT 监听回调）或被订单超时关闭了
				return fail(code.ApprovalNotPending)
			}
			return nil
		},
	})
}

// failUnless 原逻辑返回的业务码：成功码 → nil，其余原样当失败码回给前端。
func failUnless(ret int) *Fail {
	if code.IsSuccess(ret) {
		return nil
	}
	return fail(ret)
}

// readDetail 跑一条返回 jsonb 文本的查询，解成 map。
func readDetail(ctx context.Context, sql string, id int64) (map[string]any, error) {
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx, sql, id).Scan(&raw); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := sonic.UnmarshalString(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
