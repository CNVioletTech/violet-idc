package billing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GetInvoice 用户端：账单详情（含明细）。校验账单归属当前租户。
func (s *BillingService) GetInvoice(ctx context.Context, c *app.RequestContext, req *billing.GetInvoiceReq) (*billing.InvoiceInfo, int) {
	view := s.billingRepo.FindByID(ctx, req.GetId())
	if view == nil {
		hlog.CtxWarnf(ctx, "Invoice not found, id=%v", req.GetId())
		return nil, code.InvoiceNotFound
	}

	// 校验归属，fail-closed：身份缺失或租户解析为 0 一律拒绝。
	// 旧写法 `tid > 0 && ...` 在 tid=0 时整体短路，可读任意账单详情。
	identity, ok := middleware.GetUserIdentity(c)
	if !ok || identity == nil {
		return nil, code.InvoiceTenantMismatch
	}
	tid := s.findTenantIDByUserID(ctx, c, identity.UserID)
	if tid <= 0 || view.TenantId != tid {
		hlog.CtxWarnf(ctx, "Invoice tenant mismatch: invoice=%d expected=%d", view.TenantId, tid)
		return nil, code.InvoiceTenantMismatch
	}

	info := utils.Copy[billing.InvoiceInfo](view)
	fillInvoiceInfo(info, view)
	enrichInvoiceIdentities(ctx, []*billing.InvoiceInfo{info})
	return info, code.BillingSuccess
}
