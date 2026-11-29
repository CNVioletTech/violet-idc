package tenant_service

import (
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *TenantService) AdminUpdateTenant(ctx context.Context, c *app.RequestContext, req *tenant.AdminUpdateTenantReq) (*tenant.CommonResp, int) {
	var resp tenant.CommonResp

	existing := s.tenantRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "Tenant not found for update, id=%v", req.Id)
		return &resp, code.TenantNotFound
	}

	// 仅更新提交的字段(部分更新)
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.TenantType != nil {
		existing.Type = int16(*req.TenantType)
	}
	if req.ContactPhone != nil {
		existing.ContactPhone = zeronull.Text(*req.ContactPhone)
	}
	if req.ContactEmail != nil {
		existing.ContactEmail = zeronull.Text(*req.ContactEmail)
	}
	if req.RealNameStatus != nil {
		existing.RealNameStatus = int16(*req.RealNameStatus)
	}
	if req.Remark != nil {
		existing.Remark = zeronull.Text(*req.Remark)
	}
	// ContactName / Address / CreditLevel / Extra 落入 extra JSONB
	utils.CopyInto(existing, req)

	ok := s.tenantRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update Tenant failed, id=%v", req.Id)
		return &resp, code.TenantUpdateFailed
	}

	return &resp, code.TenantSuccess
}
