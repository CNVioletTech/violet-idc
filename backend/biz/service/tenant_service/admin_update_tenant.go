package tenant_service

import (
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/service/contact_service"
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

	oldEmail, oldPhone := string(existing.ContactEmail), string(existing.ContactPhone)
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
	// 实名状态不再走通用更新接口改（2.6.0.0）：以前这里不校验、不留痕，谁有「租户-更新」谁就能改。
	// 现在要用专门的「设置实名状态」（必须填原因、记日志、单独的权限点，见 real_name_status.go）。
	// 字段仍然接受：值和当前一样就忽略（兼容整份表单原样提交的老写法）；不一样整个请求拒绝，什么都不保存。
	if req.RealNameStatus != nil && int16(*req.RealNameStatus) != existing.RealNameStatus {
		hlog.CtxWarnf(ctx, "AdminUpdateTenant: 通用接口想把租户 %d 的实名状态从 %d 改成 %d，拒绝（要用设置实名状态接口）",
			req.Id, existing.RealNameStatus, *req.RealNameStatus)
		return &resp, code.TenantRealNameStatusUseDedicated
	}
	if req.Remark != nil {
		existing.Remark = zeronull.Text(*req.Remark)
	}
	// 管理员改的联系方式算核过：改了哪项就去掉哪项的「没核过」标记，没改的保持原样。
	// 标记在 extra 里，请求带了 extra 时整列会被换掉，所以先记下来、拷完再写回去。
	mark := contact_service.Unverified(existing.Extra)
	if string(existing.ContactEmail) != oldEmail {
		mark.Email = ""
	}
	if string(existing.ContactPhone) != oldPhone {
		mark.Phone, mark.PhoneBefore = "", ""
	}
	// ContactName / Address / CreditLevel / Extra 落入 extra JSONB
	utils.CopyInto(existing, req)
	if contact_service.Unverified(existing.Extra) != mark {
		existing.Extra = contact_service.WithUnverified(existing.Extra, mark)
	}

	ok := s.tenantRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update Tenant failed, id=%v", req.Id)
		return &resp, code.TenantUpdateFailed
	}

	return &resp, code.TenantSuccess
}
