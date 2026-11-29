package admin_role_service

import (
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminRoleService) GetRole(ctx context.Context, c *app.RequestContext, req *admin_role.GetRoleReq) (*admin_role.RoleInfo, int) {
	// Find entity by ID
	result := s.roleRepo.FindByID(ctx, req.RoleId)
	if result == nil {
		return nil, code.RecordNotFound
	}

	return toRoleInfo(result), code.Success
}
