package tenant_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *TenantService) GetMyTenant(ctx context.Context, c *app.RequestContext, req *tenant.GetMyTenantReq) (*tenant.TenantInfo, int) {
	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		hlog.CtxWarnf(ctx, "GetMyTenant: missing user identity")
		return nil, code.TenantUserIdentityMissing
	}

	result := s.tenantRepo.FindByUserId(ctx, userID)
	if result == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户
			result = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if result == nil {
		hlog.CtxWarnf(ctx, "Tenant not found for user_id=%v", userID)
		return nil, code.TenantNotFound
	}

	info := utils.Copy[tenant.TenantInfo](result)
	fillTenantInfo(info, result)
	return info, code.TenantSuccess
}
