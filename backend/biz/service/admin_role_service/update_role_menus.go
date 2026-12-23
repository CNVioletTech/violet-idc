package admin_role_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// UpdateRoleMenus 保存角色的权限点。
//
// roles.menu 快照的语义是「已授权集合」——只写勾中的行。
// 早先这里写的是「全表 + checked 标记」，而读取侧 collectAuthorities 只认
// authority 不看 checked，于是保存一次权限就把全部权限点授给了该角色：
// 运营哪怕一个都不勾，该角色照样能调所有管理端接口。语义统一到这里为准。
func (s *AdminRoleService) UpdateRoleMenus(ctx context.Context, c *app.RequestContext, req *admin_role.UpdateRoleMenusReq) (*admin_role.CommonResp, int) {
	var resp admin_role.CommonResp

	scope := middleware.CurrentAdminScope(ctx, c)
	existing := s.roleRepo.FindByID(ctx, req.RoleId)
	if existing == nil {
		return nil, code.RecordNotFound
	}
	if deny := checkRoleEditable(ctx, c, scope, existing); deny != 0 {
		return nil, deny
	}

	var checkMenus = map[int64]struct{}{}
	for _, menuId := range req.MenuIds {
		checkMenus[menuId] = struct{}{}
	}

	menus := s.menuRepo.FindAll(ctx)
	menusDto := utils.ArrCopyPtr[entity.MenuInfo](menus)

	checked := true
	granted := make([]*entity.MenuInfo, 0, len(checkMenus))
	for i, menu := range menusDto {
		if _, ok := checkMenus[menu.Id]; !ok {
			continue
		}
		// 自己没有的权限不能给别人：两个权限小的账号互相勾一遍，就都成了权限大的
		if !scope.Has(string(menu.Authority)) {
			hlog.CtxWarnf(ctx, "[ROLE] 拒绝分配自己没有的权限 role=%d authority=%s by=%d",
				req.RoleId, string(menu.Authority), utils.CurrentAdminID(c))
			return nil, code.AdminBeyondOwnScope
		}
		menusDto[i].Checked = &checked
		granted = append(granted, menusDto[i])
	}

	ok := s.roleRepo.UpdateRoleMenus(ctx, req.RoleId, granted)
	if !ok {
		hlog.CtxErrorf(ctx, "update Role menus failed, id=%v", req.RoleId)
		return &resp, code.UpdateFailed
	}

	// 立即失效该角色的权限缓存：否则收回的权限最长仍放行 authCacheTTL(5min)。
	middleware.InvalidateCachedAuthorities(req.RoleId)

	return &resp, code.Success
}
