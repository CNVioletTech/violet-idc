package tenant_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *TenantService) UpdateMyTenant(ctx context.Context, c *app.RequestContext, req *tenant.UpdateMyTenantReq) (*tenant.CommonResp, int) {
	var resp tenant.CommonResp

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		hlog.CtxWarnf(ctx, "UpdateMyTenant: missing user identity")
		return &resp, code.TenantUserIdentityMissing
	}

	existing := s.tenantRepo.FindByUserId(ctx, userID)
	if existing == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户
			existing = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if existing == nil {
		hlog.CtxWarnf(ctx, "Tenant not found for user_id=%v", userID)
		return &resp, code.TenantNotFound
	}

	// 冻结/注销状态不允许修改
	if existing.Status == tenantStatusFrozen {
		return &resp, code.TenantFrozen
	}
	if existing.Status == tenantStatusClosed {
		return &resp, code.TenantClosed
	}

	// 仅修改提交字段
	if req.Name != nil {
		existing.Name = *req.Name
	}
	// 联系方式是通知的收件人，改成新的要收验证码（见 contact_change.go）；不通过整个请求都不保存
	if ret := applyMyContact(ctx, existing, req.ContactEmail, req.ContactPhone, bindContactCodes(c)); ret != code.Success {
		return &resp, ret
	}
	// ContactName 与 Address 没有直接列, 跳过 (落地需扩展 entity 或入 extra)

	if !s.tenantRepo.Update(ctx, existing) {
		hlog.CtxErrorf(ctx, "update Tenant failed, user_id=%v", userID)
		return &resp, code.TenantUpdateFailed
	}

	return &resp, code.TenantSuccess
}
