package tenant_service

import (
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *TenantService) AdminUnfreezeTenant(ctx context.Context, c *app.RequestContext, req *tenant.AdminUnfreezeTenantReq) (*tenant.CommonResp, int) {
	var resp tenant.CommonResp

	existing := s.tenantRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "Tenant not found for unfreeze, id=%v", req.Id)
		return &resp, code.TenantNotFound
	}

	if existing.Status == tenantStatusClosed {
		hlog.CtxWarnf(ctx, "Tenant already closed, id=%v", req.Id)
		return &resp, code.TenantInvalidStatus
	}
	if existing.Status == tenantStatusActive {
		// 已是正常状态 (幂等)
		return &resp, code.TenantSuccess
	}

	ok := s.tenantRepo.UpdateStatus(ctx, req.Id, tenantStatusActive)
	if !ok {
		hlog.CtxErrorf(ctx, "unfreeze Tenant failed, id=%v", req.Id)
		return &resp, code.TenantUnfreezeFailed
	}

	return &resp, code.TenantSuccess
}
