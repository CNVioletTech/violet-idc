package admin_role_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminRoleService) CreateRole(ctx context.Context, c *app.RequestContext, req *admin_role.CreateRoleReq) (*admin_role.CommonResp, int) {
	var resp admin_role.CommonResp

	if isReservedRoleCode(req.RoleCode) {
		return nil, code.SuperAdminCodeReserved
	}

	// Convert request to entity
	entityData := utils.Copy[entity.Role](req)

	// 字段对齐：HTTP 层是 roleCode/roleName，entity 是 Code/Name，utils.Copy 名字对不上会静默丢弃，
	// 建出 code 为空的角色 —— RBAC 按 code 匹配权限，等于角色不可用
	entityData.Code = req.RoleCode
	entityData.Name = req.RoleName

	// Create entity in database
	ok := s.roleRepo.Create(ctx, entityData)
	if !ok {
		return nil, code.CreateFailed
	}

	return &resp, code.Success
}
