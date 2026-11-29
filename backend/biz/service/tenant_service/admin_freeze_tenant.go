package tenant_service

import (
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Status 取值: 1正常 2冻结 3欠费 4注销
const (
	tenantStatusActive = 1
	tenantStatusFrozen = 2
	tenantStatusClosed = 4
)

func (s *TenantService) AdminFreezeTenant(ctx context.Context, c *app.RequestContext, req *tenant.AdminFreezeTenantReq) (*tenant.CommonResp, int) {
	var resp tenant.CommonResp

	existing := s.tenantRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "Tenant not found for freeze, id=%v", req.Id)
		return &resp, code.TenantNotFound
	}

	if existing.Status == tenantStatusClosed {
		hlog.CtxWarnf(ctx, "Tenant already closed, id=%v", req.Id)
		return &resp, code.TenantInvalidStatus
	}
	if existing.Status == tenantStatusFrozen {
		// 已冻结视为成功 (幂等)
		return &resp, code.TenantSuccess
	}

	ok := s.tenantRepo.UpdateStatus(ctx, req.Id, tenantStatusFrozen)
	if !ok {
		hlog.CtxErrorf(ctx, "freeze Tenant failed, id=%v", req.Id)
		return &resp, code.TenantFreezeFailed
	}

	return &resp, code.TenantSuccess
}
