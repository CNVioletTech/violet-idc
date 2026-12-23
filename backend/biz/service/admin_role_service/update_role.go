package admin_role_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminRoleService) UpdateRole(ctx context.Context, c *app.RequestContext, req *admin_role.UpdateRoleReq) (*admin_role.CommonResp, int) {
	var resp admin_role.CommonResp

	existing := s.roleRepo.FindByID(ctx, req.RoleId)
	if existing == nil {
		return nil, code.RecordNotFound
	}

	if deny := checkRoleEditable(ctx, c, middleware.CurrentAdminScope(ctx, c), existing); deny != 0 {
		return nil, deny
	}
	// 编码没变（编辑框把原值带回来）不算改；改成或改掉超管编码都不行
	if req.RoleCode != nil && *req.RoleCode != "" && *req.RoleCode != existing.Code &&
		(isReservedRoleCode(*req.RoleCode) || existing.Code == middleware.SuperAdminRoleCode) {
		return nil, code.SuperAdminCodeReserved
	}

	utils.CopyInto(existing, req)
	// 同 CreateRole 的字段对齐问题：CopyInto 也搬不动 roleCode/roleName。
	// 与 CopyInto 的「跳过零值」语义保持一致，空串视为不改，避免把 code 改空导致 RBAC 失效
	if req.RoleCode != nil && *req.RoleCode != "" {
		existing.Code = *req.RoleCode
	}
	if req.RoleName != nil && *req.RoleName != "" {
		existing.Name = *req.RoleName
	}

	ok := s.roleRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}

	// 角色状态/编码变更可能影响鉴权，立即失效权限缓存避免旧缓存放行。
	middleware.InvalidateCachedAuthorities(req.RoleId)

	return &resp, code.Success
}
