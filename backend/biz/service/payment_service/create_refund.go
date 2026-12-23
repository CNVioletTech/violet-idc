package payment_service

import (
	"Printf/backend_template/biz/utils"
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// CreateRefund 用户端发起退款申请
//
// 流程参考 architecture.md §5.4：
//  1. 校验原支付单存在且状态=success
//  2. 校验退款金额 <= 已支付 - 已退款
//  3. 创建 refund 记录(status=pending)
//
// 这里**不写** transaction_records：申请只是待审批的意向，钱还没动。
// 退款流水统一由 AdminApproveRefund 在退款真正完成时写唯一一条。
func (s *PaymentService) CreateRefund(ctx context.Context, c *app.RequestContext, req *payment.CreateRefundReq) (*payment.CommonResp, int) {
	resp := &payment.CommonResp{}

	if req.GetPaymentId() <= 0 {
		return resp, code.PaymentModNotFound
	}
	if req.GetRefundAmount() == "" {
		return resp, code.RefundAmountInvalid
	}

	// 所有权 fail-closed：租户缺失（tenant_resolver 未注入/匿名）一律拒绝，
	// 否则 repo 层的 `req.TenantId > 0 && ...` 归属校验会被 0 短路，
	// 任何登录用户可对任意支付单发起退款申请（与 ListPayment 的处理对齐）。
	tenantID := currentTenantID(c)
	if tenantID <= 0 {
		return resp, code.PaymentUserIdentityMissing
	}

	// 退款方式白名单：只认 original（原路退回）/ balance（退到资产账户）。
	// 任意字符串直通会污染 refunds.remark，进而影响审批时的退款去向判定。
	method := req.GetRefundMethod()
	switch method {
	case "", "original", "balance":
		// 不传：渠道会自动打款的原路退回，不会的退到余额（repo.defaultRefundMethod）
	default:
		return resp, code.RefundAmountInvalid
	}

	createReq := &repo.CreateRefundReq{
		TenantId:     tenantID,
		PaymentId:    req.GetPaymentId(),
		RefundAmount: req.GetRefundAmount(),
		Reason:       req.GetReason(),
		RefundMethod: method,
	}

	refund, c2 := s.paymentRepo.CreateRefund(ctx, createReq)
	if c2 != code.Success {
		hlog.CtxErrorf(ctx, "create refund failed: code=%d payment_id=%d", c2, req.GetPaymentId())
		return resp, mapRepoCode(c2)
	}
	if refund != nil {
		utils.SetCreatedID(c, refund.Id)
	}
	resp.Code = int32(code.RefundSuccess)
	resp.Msg = "退款申请已提交"
	return resp, code.RefundSuccess
}
