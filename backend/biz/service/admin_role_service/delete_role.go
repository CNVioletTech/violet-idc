package admin_role_service

import (
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminRoleService) DeleteRole(ctx context.Context, c *app.RequestContext, req *admin_role.DeleteRoleReq) (*admin_role.CommonResp, int) {
	var resp admin_role.CommonResp

	// Delete entity by ID
	ok := s.roleRepo.Delete(ctx, req.RoleId)
	if !ok {
		return nil, code.DeleteFailed
	}

	return &resp, code.Success
}
