package billing_service

import (
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminVoidInvoice 管理端：作废账单。
//
// 状态约束：仅未支付（0）/逾期（2）账单可作废；已支付（1）/已作废（3）拒绝。
func (s *BillingService) AdminVoidInvoice(ctx context.Context, c *app.RequestContext, req *billing.AdminVoidInvoiceReq) (*billing.CommonResp, int) {
	resp := &billing.CommonResp{}

	repoReq := &repo.VoidInvoiceReq{
		InvoiceId: req.GetId(),
		Reason:    req.GetReason(),
	}
	codeRet := s.billingRepo.AdminVoidInvoice(ctx, repoReq)
	if codeRet != code.BillingSuccess {
		hlog.CtxWarnf(ctx, "AdminVoidInvoice failed: id=%v code=%d", req.GetId(), codeRet)
		return resp, codeRet
	}

	resp.Code = 0
	return resp, code.BillingSuccess
}
