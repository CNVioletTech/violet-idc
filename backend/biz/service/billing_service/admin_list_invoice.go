package billing_service

import (
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListInvoice 管理端：分页列出账单（支持租户/账单号/类型/状态/时间筛选）。
func (s *BillingService) AdminListInvoice(ctx context.Context, c *app.RequestContext, req *billing.AdminListInvoiceReq) (*billing.AdminListInvoiceResp, int) {
	resp := &billing.AdminListInvoiceResp{
		List:  []*billing.InvoiceInfo{},
		Count: 0,
	}

	repoReq := &repo.ListInvoiceReq{
		Page:        req.GetPage(),
		Limit:       req.GetLimit(),
		TenantId:    req.TenantId,
		UserId:      req.UserId,
		InvoiceNo:   req.InvoiceNo,
		InvoiceType: req.InvoiceType,
		Status:      req.Status,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
	}

	result := s.billingRepo.AdminListInvoice(ctx, repoReq)
	if result == nil {
		return resp, code.BillingSuccess
	}

	resp.List = utils.ArrCopyPtr[billing.InvoiceInfo](result.List)
	fillInvoiceInfos(resp.List, result.List)
	enrichInvoiceIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.BillingSuccess
}
