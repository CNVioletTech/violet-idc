package billing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListInvoice 用户端：列出当前租户的账单。
//
// 当前实现：以登录用户的 user_id 作为筛选 tenant_id 的依据
// （tenants.user_id 与 invoices.tenant_id 通常 1:1，简化处理；
//
//	后续若引入多租户切换，应从 ctx 中提取 active tenant id）。
func (s *BillingService) ListInvoice(ctx context.Context, c *app.RequestContext, req *billing.ListInvoiceReq) (*billing.ListInvoiceResp, int) {
	resp := &billing.ListInvoiceResp{
		List:  []*billing.InvoiceInfo{},
		Count: 0,
	}

	repoReq := &repo.ListInvoiceReq{
		Page:        req.GetPage(),
		Limit:       req.GetLimit(),
		InvoiceType: req.InvoiceType,
		Status:      req.Status,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
	}

	// 租户隔离：无身份直接拒绝，避免未认证请求拿到全部租户账单
	identity, ok := middleware.GetUserIdentity(c)
	if !ok || identity == nil {
		return resp, code.InvoiceNotFound
	}
	tenantID := s.findTenantIDByUserID(ctx, c, identity.UserID)
	if tenantID <= 0 {
		return resp, code.InvoiceNotFound
	}
	repoReq.TenantId = utils.Ptr(tenantID)

	result := s.billingRepo.ListInvoice(ctx, repoReq)
	if result == nil {
		return resp, code.BillingSuccess
	}

	resp.List = utils.ArrCopyPtr[billing.InvoiceInfo](result.List)
	fillInvoiceInfos(resp.List, result.List)
	enrichInvoiceIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.BillingSuccess
}
