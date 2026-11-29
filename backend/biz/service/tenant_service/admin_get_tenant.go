package tenant_service

import (
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *TenantService) AdminGetTenant(ctx context.Context, c *app.RequestContext, req *tenant.AdminGetTenantReq) (*tenant.TenantInfo, int) {
	result := s.tenantRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "Tenant not found, id=%v", req.Id)
		return nil, code.TenantNotFound
	}

	info := utils.Copy[tenant.TenantInfo](result)
	fillTenantInfo(info, result)
	return info, code.TenantSuccess
}
