package admin_role_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminRoleService) GetRoleMenus(ctx context.Context, c *app.RequestContext, req *admin_role.GetRoleMenusReq) (*admin_role.GetRoleMenusResp, int) {
	allMenus := s.menuRepo.FindAll(ctx)
	menus := utils.ArrCopyPtr[admin_menu.MenuInfo](allMenus)
	fillRoleMenuTimes(menus, allMenus)

	// 快照即已授权集合。checked 显式为 false 的行是旧版「全表 + 标记」写法
	// 留下的脏数据，不能当成已勾选回显——否则运营打开就看到全勾，
	// 一保存真的把全部权限授出去。checked 缺失(nil)的是 seed 快照，算已授权。
	checkedMenus := s.roleRepo.GetRoleMenus(ctx, req.RoleId)
	checkedIDs := make(map[int64]bool, len(checkedMenus))
	for _, m := range checkedMenus {
		if m.Checked != nil && !*m.Checked {
			continue
		}
		checkedIDs[m.Id] = true
	}

	checked := true
	for _, m := range menus {
		if checkedIDs[m.Id] {
			m.Checked = &checked
		}
	}

	return &admin_role.GetRoleMenusResp{Menus: menus}, code.Success
}
