package admin_role_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"
	"fmt"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// countRoleMenus 查角色当前已授权的权限点条数（带错误返回，查库失败时 fail-closed，
// 不能像 GetRoleMenus 那样吞错返回 0 而放行空列表覆盖）。测试可替换此函数模拟查库失败。
var countRoleMenus = countRoleGrantedMenus

func countRoleGrantedMenus(ctx context.Context, roleID int64) (int64, error) {
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(menu::text, '[]') FROM roles WHERE id = $1`, roleID,
	).Scan(&raw); err != nil {
		return 0, err
	}
	var menus []entity.MenuInfo
	if err := sonic.UnmarshalString(raw, &menus); err != nil {
		return 0, fmt.Errorf("parse role menus json: %w", err)
	}
	var n int64
	for _, m := range menus {
		if m.Checked == nil || *m.Checked {
			n++
		}
	}
	return n, nil
}

// UpdateRoleMenus 保存角色的权限点。
//
// roles.menu 快照的语义是「已授权集合」——只写勾中的行。
// 早先这里写的是「全表 + checked 标记」，而读取侧 collectAuthorities 只认
// authority 不看 checked，于是保存一次权限就把全部权限点授给了该角色：
// 运营哪怕一个都不勾，该角色照样能调所有管理端接口。语义统一到这里为准。
func (s *AdminRoleService) UpdateRoleMenus(ctx context.Context, c *app.RequestContext, req *admin_role.UpdateRoleMenusReq) (*admin_role.CommonResp, int) {
	var resp admin_role.CommonResp

	scope := middleware.CurrentAdminScope(ctx, c)
	role := s.roleRepo.FindByID(ctx, req.RoleId)
	if role == nil {
		return nil, code.RecordNotFound
	}
	if deny := checkRoleEditable(ctx, c, scope, role); deny != 0 {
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

	// 这个角色原来有权限、这次一项都没勾：没带确认标记就拦下。
	// 页面没取到权限树时交上来的就是空列表，存进去底下的管理员马上全部没有权限；
	// 查现有权限出错时 fail-closed 直接拒掉，绝不按「原来 0 项」放行。
	if len(granted) == 0 {
		existingCount, err := countRoleMenus(ctx, req.RoleId)
		if err != nil {
			hlog.CtxErrorf(ctx, "count role menus failed, id=%v: %v", req.RoleId, err)
			return &resp, code.UpdateFailed
		}
		if utils.BlockReplaceToEmpty(ctx, c, 0, existingCount, "权限") {
			return nil, code.ReplaceToEmptyNeedsConfirm
		}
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
