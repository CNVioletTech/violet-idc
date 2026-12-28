package tenant_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/service/realname_service"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 实名状态: 0未实名 1已实名 2审核中 3认证失败
const (
	realNameStatusVerified int16 = 1
	realNameStatusReview   int16 = 2
)

// 租户类型: 1个人 2企业
const (
	tenantTypeIndividual = 1
	tenantTypeEnterprise = 2
)

func (s *TenantService) SubmitRealName(ctx context.Context, c *app.RequestContext, req *tenant.SubmitRealNameReq) (*tenant.CommonResp, int) {
	var resp tenant.CommonResp

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		hlog.CtxWarnf(ctx, "SubmitRealName: missing user identity")
		return &resp, code.TenantUserIdentityMissing
	}

	// 校验类型
	if req.TenantType != tenantTypeIndividual && req.TenantType != tenantTypeEnterprise {
		return &resp, code.TenantRealNameInvalidType
	}
	// 企业必须填写 company_name / business_license / legal_person
	if req.TenantType == tenantTypeEnterprise {
		if req.CompanyName == nil || *req.CompanyName == "" ||
			req.BusinessLicense == nil || *req.BusinessLicense == "" ||
			req.LegalPerson == nil || *req.LegalPerson == "" {
			return &resp, code.TenantRealNameEnterpriseRequired
		}
	}

	existing := s.tenantRepo.FindByUserId(ctx, userID)
	if existing == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）。
			// 实名是租户级动作，路由层只有 owner/admin 走得到这里
			// （见 middleware.memberRoleAllows：非 GET 且不在财务/个人白名单内）。
			existing = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if existing == nil {
		hlog.CtxWarnf(ctx, "Tenant not found for user_id=%v", userID)
		return &resp, code.TenantNotFound
	}

	// 已实名不允许重复提交; 审核中需提示
	if existing.RealNameStatus == realNameStatusVerified {
		return &resp, code.TenantRealNameAlreadyDone
	}
	if existing.RealNameStatus == realNameStatusReview {
		return &resp, code.TenantRealNameInReview
	}

	// 序列化 real_name_info (Struct -> JSON)。
	// 落库前先过一遍证件号保护：身份证/护照号换成掩码，全量号加密后另存
	// <key>_enc —— 人工提交这条路径以前是明文进 jsonb，和插件核验那条路径
	// （只存掩码 + cert_no_enc 密文）标准不一致。
	//
	// 加密器不可用时**拒绝提交**（fail-closed），不再"记条 warn 然后明文落库"。
	// 原来的降级看着温和，实际后果是：一批身份证号明文躺在 tenants.real_name_info
	// 这个 jsonb 列里，随备份、从库、慢查询日志一起扩散，而且事后无法补救
	// （没人知道哪些行是降级期间写的）。渠道核验那条路径（realname_service.Start）
	// 早就是拒绝发起，两条路径的标准必须一致——否则用户只要走人工提交
	// 就能绕过这个约束。
	if req.RealNameInfo != nil {
		info := req.RealNameInfo.AsMap()
		if !realname_service.ProtectCertFields(info) {
			hlog.CtxErrorf(ctx, "SubmitRealName: KYC 加密器未配置(APP_SECURITY_REAL_KYC_*)，拒绝提交 user_id=%v", userID)
			return &resp, code.TenantRealNameCipherUnavailable
		}
		if buf, err := sonic.Marshal(info); err == nil {
			existing.RealNameInfo = string(buf)
		}
	}

	// 把扩展字段 (company / business_license / legal_person / address / contact_name) 序列化进 extra JSONB
	extra := map[string]any{
		"contact_name": req.ContactName,
	}
	if req.CompanyName != nil {
		extra["company_name"] = *req.CompanyName
	}
	if req.BusinessLicense != nil {
		extra["business_license"] = *req.BusinessLicense
	}
	if req.LegalPerson != nil {
		extra["legal_person"] = *req.LegalPerson
	}
	if req.Address != nil {
		extra["address"] = *req.Address
	}
	// extra 里也可能夹带证件号（法人身份证之类），同样 fail-closed
	if !realname_service.ProtectCertFields(extra) {
		hlog.CtxErrorf(ctx, "SubmitRealName: KYC 加密器未配置，拒绝提交(extra) user_id=%v", userID)
		return &resp, code.TenantRealNameCipherUnavailable
	}
	// 实名表单里的联系电话顺手写进客户资料，也按改联系方式的规矩来。排在别的检查后面：核验会用掉验证码。
	email, phone, ret := realNamePhone(ctx, existing, req.ContactPhone, bindContactCodes(c).Phone)
	if ret != code.Success {
		return &resp, ret
	}
	if buf, err := sonic.Marshal(extra); err == nil {
		existing.Extra = string(buf)
	}
	setContact(existing, email, phone) // 在换掉 extra 之后写：「没核过」标记就在 extra 里

	existing.Type = int16(req.TenantType)
	existing.RealNameStatus = realNameStatusReview

	if !s.tenantRepo.UpdateRealName(ctx, existing) {
		hlog.CtxErrorf(ctx, "submit real name failed, user_id=%v", userID)
		return &resp, code.TenantRealNameSubmitFailed
	}

	return &resp, code.TenantRealNameSubmitted
}
