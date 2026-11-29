package billing_service

import (
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminGetInvoice 管理端：账单详情（含明细）。
func (s *BillingService) AdminGetInvoice(ctx context.Context, c *app.RequestContext, req *billing.AdminGetInvoiceReq) (*billing.InvoiceInfo, int) {
	view := s.billingRepo.AdminGetInvoice(ctx, req.GetId())
	if view == nil {
		hlog.CtxWarnf(ctx, "Admin Invoice not found, id=%v", req.GetId())
		return nil, code.InvoiceNotFound
	}
	info := utils.Copy[billing.InvoiceInfo](view)
	fillInvoiceInfo(info, view)
	enrichInvoiceIdentities(ctx, []*billing.InvoiceInfo{info})
	return info, code.BillingSuccess
}
