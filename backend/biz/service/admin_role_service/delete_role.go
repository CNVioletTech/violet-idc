package admin_role_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminRoleService) DeleteRole(ctx context.Context, c *app.RequestContext, req *admin_role.DeleteRoleReq) (*admin_role.CommonResp, int) {
	var resp admin_role.CommonResp

	if existing := s.roleRepo.FindByID(ctx, req.RoleId); existing != nil {
		if deny := checkRoleEditable(ctx, c, middleware.CurrentAdminScope(ctx, c), existing); deny != 0 {
			return nil, deny
		}
		if existing.Code == middleware.SuperAdminRoleCode {
			return nil, code.SuperAdminCodeReserved
		}
	}

	// Delete entity by ID
	ok := s.roleRepo.Delete(ctx, req.RoleId)
	if !ok {
		return nil, code.DeleteFailed
	}
	// 还绑在这个角色上的管理员马上没有权限，不等权限缓存过期（5 分钟）
	middleware.InvalidateCachedAuthorities(req.RoleId)

	return &resp, code.Success
}
