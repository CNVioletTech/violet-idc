package payment_service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 后台「退回多收的钱」（2.6.3.1）。
//
// 收到了、没算进订单的钱（重复收款、订单已取消、金额对不上……，payments.extra.duplicate_reason，见
// order_service.ApplyGatewayMoneyTx）原来只能让客户在用户中心对那张支付单申请退款，可新控制台客户侧没有申请退款的页面，
// 后台也没有管理员发起退款的入口，这笔钱在系统里退不了。这里给管理员一个入口：对这张支付单代客户发起一笔整单退款，
// 退款单和客户申请的一样进「退款审批」（不自动审批），审批通过后走 AdminApproveRefund 里「只退这一笔、不动订单、不停机」那条路。
//
// 只有同时满足才允许：支付单已支付；记成了「没算进订单」；没有在退的退款单（待审 / 已批准 / 处理中）；还有没退的钱。
// 金额固定是可退余额（整张支付单减去已完成的退款：客户先部分退过的，这里退剩下的，第四轮复核 四-P2-2）。
// 退款方式和客户申请同一个白名单（original 原路退回 / balance 退到余额），不传时渠道会自动打款的原路退回、不会的退到余额；
// 不会自动打款的渠道选了原路退回，系统只登记，钱要管理员自己打（回包 manual_payout / notices 说明，见 refund_notice.go）。
// 外币收款（repo.IsForeignPayment）只能退到余额，原路退回回 60846（交给渠道的是本位币金额会少退，第四轮复核 既-1 止血）。
// 权限沿用「退款-通过」（middleware.adminAuthorityAliases），不新加权限点。允许发起人自己审批（很多站只有一个超管），
// 审批详情带 initiated_by_admin / initiated_by_me 让前端认出来，发起、审批各写一条操作日志（审批那条见 writeDuplicateRefundApproveAudit）。

// DuplicateRefundAuditModule 「退回多收的钱」写进操作日志（operation_records）的模块名。
const DuplicateRefundAuditModule = "payment"

// defaultDuplicateRefundReason 管理员没填原因时退款单上的原因（客户在自己的退款记录里也看得到）。
const defaultDuplicateRefundReason = "退回多收的钱（管理员代发起）"

// AdminRefundDuplicatePayment POST /api/v1/admin/payments/:id/duplicate-refund
//
// body（都可选）：{"refund_method": "original" | "balance", "reason": "…"}
// 成功：60830，data = {refund_id, refund_no, amount（可退余额）, refund_method, manual_payout（要自己打款）, notices}；
// 不是多收的钱 60845；有在退的或已退完 60835；外币收款选了原路退回 60846；支付单不存在 60804；支付单不是已支付 60806；退款方式不认识 60840。
func AdminRefundDuplicatePayment(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.PaymentModNotFound)
		return
	}
	adminID := utils.CurrentAdminID(c)
	if adminID <= 0 {
		utils.Error(ctx, c, code.PaymentUserIdentityMissing)
		return
	}
	var body struct {
		RefundMethod string `json:"refund_method"`
		Reason       string `json:"reason"`
	}
	if raw := c.Request.Body(); len(raw) > 0 {
		if err := sonic.Unmarshal(raw, &body); err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
	}
	refund, ret := RefundDuplicatePayment(ctx, id, adminID, body.RefundMethod, body.Reason, auditFromRequest(c))
	if ret != code.RefundSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	notices := RefundNotices(ctx, utils.RequestLang(ctx, c), refund.Id)
	utils.Ok(ctx, c, code.RefundSuccess, map[string]any{
		"refund_id": refund.Id, "refund_no": refund.RefundNo, "amount": refund.Amount, "refund_method": string(refund.Remark),
		"manual_payout": hasNotice(notices, NoticeManualPayout), "notices": notices,
	})
}

// requestAudit 写审计用的请求信息。
type requestAudit struct{ url, method, ua, ip string }

func auditFromRequest(c *app.RequestContext) requestAudit {
	return requestAudit{
		url: string(c.Request.URI().Path()), method: string(c.Method()),
		ua: string(c.UserAgent()), ip: c.ClientIP(),
	}
}

// RefundDuplicatePayment 管理员代客户对一张「没算进订单」的支付单发起整笔退款（规矩见文件头）。回退款单和业务码。
func RefundDuplicatePayment(ctx context.Context, paymentID, adminID int64, method, reason string, audit requestAudit) (*entity.Refund, int) {
	switch method {
	case "", "original", "balance":
	default:
		return nil, code.RefundAmountInvalid // 和客户申请同一个白名单、同一个码（CreateRefund）
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = defaultDuplicateRefundReason
	}
	reason = truncRunes(reason, 200)
	refund, rc := Get().paymentRepo.CreateRefund(ctx, &repo.CreateRefundReq{
		PaymentId:     paymentID,
		Reason:        reason,
		RefundMethod:  method,
		OnlyUnapplied: true,
		AdminID:       adminID,
		AfterInsert: func(ctx context.Context, tx pgx.Tx, r *entity.Refund, paymentNo string) error {
			return writeDuplicateRefundAudit(ctx, tx, adminID, r, paymentNo, audit)
		},
	})
	if rc != code.Success {
		hlog.CtxWarnf(ctx, "RefundDuplicatePayment: payment_id=%d admin=%d code=%d", paymentID, adminID, rc)
		return nil, mapRepoCode(rc)
	}
	hlog.CtxInfof(ctx, "RefundDuplicatePayment: 管理员 %d 对支付单 %d 发起退回多收的钱，退款单 %s（%s，%s），等退款审批",
		adminID, paymentID, refund.RefundNo, refund.Amount, refund.Remark)
	return refund, code.RefundSuccess
}

// writeDuplicateRefundAudit 写一条操作日志：谁、对哪张支付单、建了哪张退款单、多少钱、退到哪。和退款单在同一个事务里。
func writeDuplicateRefundAudit(ctx context.Context, tx pgx.Tx, adminID int64, r *entity.Refund, paymentNo string, audit requestAudit) error {
	var adminName, payMethod string
	_ = tx.QueryRow(ctx, `SELECT payment_method FROM payments WHERE id = $1`, r.PaymentId).Scan(&payMethod)
	method := string(r.Remark) // 建单时定下来的退款方式（没指定的已经按渠道取了默认）
	manual := repo.RefundNeedsManualPayout("", payMethod, method)
	_ = tx.QueryRow(ctx, `SELECT username FROM admins WHERE id = $1`, adminID).Scan(&adminName)
	params, _ := sonic.MarshalString(map[string]any{
		"payment_id": r.PaymentId, "payment_no": paymentNo, "refund_id": r.Id, "refund_no": r.RefundNo,
		"amount": r.Amount, "refund_method": method,
	})
	desc := fmt.Sprintf("退回多收的钱：支付单 %s，生成退款单 %s（%s，%s），待退款审批", paymentNo, r.RefundNo, r.Amount, duplicateRefundMethodWord(method, manual))
	_, err := tx.Exec(ctx, `
		INSERT INTO operation_records
		    (user_id, module, description, url, request_method, method,
		     params, comments, browser, ip, status, tenant_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0, $11, NOW(), NOW())`,
		adminID, DuplicateRefundAuditModule, truncRunes(desc, 255), truncRunes(audit.url, 512), truncRunes(audit.method, 16),
		"payment_service.RefundDuplicatePayment", params,
		fmt.Sprintf("操作员 %s(id=%d) 代客户发起", adminName, adminID),
		truncRunes(audit.ua, 64), truncRunes(audit.ip, 64), r.TenantId)
	return err
}

// writeDuplicateRefundApproveAudit 后台「退回多收的钱」代发起的退款单审批通过后，给审批人记一条操作日志：
// 哪张退款单、哪张支付单、多少钱、发起人是谁，发起人自己审批的注明（自己审批是允许的，第四轮复核 四-P2-4）。
// 原退款审批接口和审批中心最后一步都走 AdminApproveRefund，两条路都记。客户自己申请的退款单不记（没有发起人）。
// 钱已经退出去了：写失败只记 ERROR，不影响审批结果（审批中心另有审批记录 approval_records）。
func writeDuplicateRefundApproveAudit(ctx context.Context, c *app.RequestContext, refundID, approverID int64) {
	if refundID <= 0 || approverID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	var (
		initiator                           int64
		refundNo, paymentNo, amount         string
		method, initiatorName, approverName string
		tenantID                            int64
		manual                              bool
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE((r.extra->>'initiated_by_admin')::bigint, 0), r.refund_no, COALESCE(p.payment_no, ''),
		       r.amount::numeric::text, COALESCE(r.extra->>'refund_method', ''), r.tenant_id,
		       COALESCE((SELECT username FROM admins WHERE id = (r.extra->>'initiated_by_admin')::bigint), ''),
		       COALESCE((SELECT username FROM admins WHERE id = $2), ''),
		       COALESCE((r.extra->>'manual_payout')::boolean, false)
		  FROM refunds r LEFT JOIN payments p ON p.id = r.payment_id
		 WHERE r.id = $1`, refundID, approverID).
		Scan(&initiator, &refundNo, &paymentNo, &amount, &method, &tenantID, &initiatorName, &approverName, &manual)
	if err != nil || initiator <= 0 {
		if err != nil {
			hlog.CtxErrorf(ctx, "退回多收的钱审批日志：读退款单 %d 失败: %v", refundID, err)
		}
		return
	}
	desc := fmt.Sprintf("退回多收的钱审批通过：退款单 %s（支付单 %s，%s，%s），发起人 %s(id=%d)",
		refundNo, paymentNo, amount, duplicateRefundMethodWord(method, manual), initiatorName, initiator)
	if initiator == approverID {
		desc += "；发起人自己审批"
	}
	params, _ := sonic.MarshalString(map[string]any{
		"refund_id": refundID, "refund_no": refundNo, "payment_no": paymentNo, "amount": amount,
		"refund_method": method, "initiated_by_admin": initiator, "approved_by": approverID,
	})
	audit := requestAudit{}
	if c != nil {
		audit = auditFromRequest(c)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO operation_records
		    (user_id, module, description, url, request_method, method,
		     params, comments, browser, ip, status, tenant_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0, $11, NOW(), NOW())`,
		approverID, DuplicateRefundAuditModule, truncRunes(desc, 255), truncRunes(audit.url, 512), truncRunes(audit.method, 16),
		"payment_service.AdminApproveRefund", params,
		fmt.Sprintf("审批人 %s(id=%d)", approverName, approverID),
		truncRunes(audit.ua, 64), truncRunes(audit.ip, 64), tenantID); err != nil {
		hlog.CtxErrorf(ctx, "退回多收的钱审批日志：写操作日志失败 refund=%d approver=%d: %v", refundID, approverID, err)
	}
}

func duplicateRefundMethodWord(method string, manual bool) string {
	if method == "balance" {
		return "退到客户余额"
	}
	if manual {
		return "原路退回，支付渠道不会自动打款，要管理员自己打款"
	}
	return "原路退回"
}

func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// enrichDuplicateRefundable 后台支付记录列表 / 详情：标出哪些单能点「退回多收的钱」、是不是只能退到余额
// （条件和 RefundDuplicatePayment / repo.CreateRefund 的 OnlyUnapplied 一致）。
func enrichDuplicateRefundable(ctx context.Context, infos []*payment.PaymentInfo) {
	ids := make([]int64, 0, len(infos))
	for _, i := range infos {
		if i != nil && i.Id > 0 {
			ids = append(ids, i.Id)
		}
	}
	if len(ids) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT p.id, COALESCE(p.currency, ''), COALESCE(p.foreign_amount::numeric::text, ''), p.amount::numeric::text,
		       p.payment_method
		  FROM payments p
		 WHERE p.id = ANY($1) AND p.status = 1 AND COALESCE(p.extra->>'duplicate_reason', '') <> ''
		   AND NOT EXISTS (SELECT 1 FROM refunds r WHERE r.payment_id = p.id AND r.status IN (0, 1, 2))
		   AND p.amount > COALESCE((SELECT SUM(r.amount) FROM refunds r WHERE r.payment_id = p.id AND r.status = 3), 0)`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "enrichDuplicateRefundable: %v", err)
		return
	}
	defer rows.Close()
	type flag struct{ ok, balanceOnly, manual bool }
	flags := map[int64]flag{}
	for rows.Next() {
		var (
			id                           int64
			cur, foreign, amount, method string
		)
		if rows.Scan(&id, &cur, &foreign, &amount, &method) == nil {
			flags[id] = flag{ok: true, balanceOnly: repo.IsForeignPayment(cur, foreign, amount), manual: globals.PaymentRefundIsManual(method)}
		}
	}
	for _, i := range infos {
		if i != nil {
			f := flags[i.Id]
			i.DuplicateRefundable, i.DuplicateRefundBalanceOnly = f.ok, f.balanceOnly
			if f.ok {
				// 弹窗用：原路退回要不要自己打款、默认该选哪个
				def := "original"
				if f.manual || f.balanceOnly {
					def = "balance"
				}
				setExtra(&i.Extra, "refund_manual_payout", f.manual)
				setExtra(&i.Extra, "refund_default_method", def)
			}
		}
	}
}
