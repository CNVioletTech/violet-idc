package admin_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminService) AdminResetUserPassword(ctx context.Context, c *app.RequestContext, req *admin.AdminResetUserPasswordReq) (*admin.CommonResp, int) {
	var resp admin.CommonResp

	// 根据 user_id 查询用户
	existing := s.userRepo.FindByID(ctx, req.UserId)
	if existing == nil {
		return nil, code.UserNotFound
	}

	// 强度校验和自助改密走同一把尺子：管理员重置出来的密码要是能设成 "123456"，
	// 强度策略就只剩注册那一个入口在守，形同虚设。
	if err := password.ValidateStrength(req.NewPassword); err != nil {
		return nil, code.PasswordTooWeak
	}

	// 哈希新密码
	hashedPassword, err := password.HashPassword(req.NewPassword)
	if err != nil {
		return nil, code.PasswordHashFailed
	}

	// 更新密码
	existing.Password = hashedPassword
	ok := s.userRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}
	// 代客重置密码多半是"账号疑似被盗"：此前签发的令牌一并作废，与客户自助改密同一套。
	middleware.MarkPasswordChanged(ctx, middleware.SubjectUser, existing.Id)

	return &resp, code.Success
}
