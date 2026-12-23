package admin_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminService) CreateAdmin(ctx context.Context, c *app.RequestContext, req *admin.CreateAdminReq) (*admin.CommonResp, int) {
	var resp admin.CommonResp

	// 和修改管理员同一条规矩：超管之外，只能建权限不超过自己的账号（见 update_admin.go）。
	// 建号时密码由自己定，能挂权限更大的角色就等于能自己登录上去用。
	if req.RoleId != nil && !middleware.CurrentAdminScope(ctx, c).CoversRole(ctx, *req.RoleId) {
		hlog.CtxWarnf(ctx, "[ADMIN] 拒绝新建权限更大的管理员 role=%d by=%d", *req.RoleId, utils.CurrentAdminID(c))
		return nil, code.AdminBeyondOwnScope
	}

	// Convert request to entity
	entityData := utils.Copy[entity.Admin](req)

	// 强度校验。管理员账号的密码比客户账号更要紧——它背后是整个后台，
	// 而这个接口此前**完全不校验**：建一个密码是 "1" 的管理员是合法操作。
	// 空密码也在这里被拦下（ValidateStrength 对空串返回 ErrPasswordTooWeak）。
	if err := password.ValidateStrength(req.Password); err != nil {
		return nil, code.PasswordTooWeak
	}

	hashedPassword, err := password.HashPassword(req.Password)
	if err != nil {
		return nil, code.PasswordHashFailed
	}
	entityData.Password = hashedPassword

	// Create entity in database
	ok := s.adminRepo.Create(ctx, entityData)
	if !ok {
		return nil, code.CreateFailed
	}

	return &resp, code.Success
}
