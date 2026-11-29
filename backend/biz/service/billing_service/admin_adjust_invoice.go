package billing_service

import (
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminAdjustInvoice 管理端：调整账单金额。
//
// req.AdjustmentAmount 是本次的**增量**（正数加、负数减），仓储层累加到
// invoices.adjustment_amount，不覆盖 —— 覆盖会抹掉 dunning 累加进同一列的滞纳金。
// 仓储层同时校验：|累加后调整额| <= 账单原始金额，且调整后应付不为负。
//
// 状态约束：仅未支付（0/draft/pending）账单可调整；已支付/已作废账单拒绝调整。
func (s *BillingService) AdminAdjustInvoice(ctx context.Context, c *app.RequestContext, req *billing.AdminAdjustInvoiceReq) (*billing.CommonResp, int) {
	resp := &billing.CommonResp{}

	repoReq := &repo.AdjustInvoiceReq{
		InvoiceId:        req.GetId(),
		AdjustmentAmount: req.GetAdjustmentAmount(),
		Reason:           req.GetReason(),
	}

	codeRet := s.billingRepo.AdminAdjustInvoice(ctx, repoReq)
	if codeRet != code.BillingSuccess {
		hlog.CtxWarnf(ctx, "AdminAdjustInvoice failed: id=%v code=%d", req.GetId(), codeRet)
		return resp, codeRet
	}

	resp.Code = 0
	return resp, code.BillingSuccess
}
