package admin_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/login_audit_service"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 登录方式（login_records.login_type），取值定义在 login_audit_service，
// 管理端与客户端写同一张表，常量只留一份免得两边漂移
const (
	loginTypePassword = login_audit_service.LoginTypePassword
	loginTypeTotp     = login_audit_service.LoginTypeTotp
)

// recordAdminLogin 在管理员登录成功后写入登录审计（login_records）
// 并回填 admins.last_login_at / last_login_ip。
//
// 该动作属于旁路审计：任何一步失败都只记 WARN 日志后继续，
// 绝不能因为审计写失败把已经通过认证的人挡在门外。
func (s *AdminService) recordAdminLogin(ctx context.Context, c *app.RequestContext, adminEntity *entity.Admin, loginType int16) {
	if adminEntity == nil || c == nil {
		return
	}

	login_audit_service.Record(ctx, c, login_audit_service.Event{
		AdminId:     adminEntity.Id,
		Username:    adminEntity.Username,
		SubjectType: login_audit_service.SubjectAdmin,
		LoginType:   loginType,
		Result:      login_audit_service.ResultSuccess,
		TenantId:    adminEntity.TenantId,
	})

	if !s.adminRepo.UpdateLastLogin(ctx, adminEntity.Id, time.Now(), c.ClientIP()) {
		hlog.CtxWarnf(ctx, "admin login audit: update admins.last_login failed, adminId=%d", adminEntity.Id)
	}
}

// recordAdminLoginFailure 记一次管理员登录失败。
//
// adminEntity 为 nil 表示这个用户名压根不存在，此时 admin_id 落库写 NULL ——
// 撞库扫号打的全是不存在的账号，正是最该留痕的那一类，不能因为凑不出外键就丢掉。
//
// reason 只能取 login_audit_service 里的枚举常量，绝不能带上密码或动态码。
func (s *AdminService) recordAdminLoginFailure(ctx context.Context, c *app.RequestContext, adminEntity *entity.Admin, username, reason string, loginType int16) {
	var adminId, tenantId int64
	if adminEntity != nil {
		adminId = adminEntity.Id
		tenantId = adminEntity.TenantId
		username = adminEntity.Username
	}
	login_audit_service.RecordFailure(ctx, c, login_audit_service.SubjectAdmin, adminId, username, reason, loginType, tenantId)
}
