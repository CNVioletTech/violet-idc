package admin_role_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_menu"
)

const roleMenuTimeLayout = "2006-01-02 15:04:05"

// fillRoleMenuTimes 回填菜单树的创建/更新时间。
//
// entity.Menu 的 CreatedAt/UpdatedAt 与 proto 的 CreateTime/UpdateTime 名字不同，
// 泛型拷贝静默丢弃。admin_menu_service 的菜单列表已经修过同一个坑
// （fillMenuTimes），角色菜单树走的是另一个包的另一处拷贝，漏在外面：
// 同一个 MenuInfo 结构，/admin/menus 有时间、/admin/role/:id/menus 恒为空串。
func fillRoleMenuTimes(infos []*admin_menu.MenuInfo, rows []entity.Menu) {
	if len(infos) != len(rows) {
		return
	}
	for i, info := range infos {
		if info == nil {
			continue
		}
		info.CreateTime = rows[i].CreatedAt.ToTime().Format(roleMenuTimeLayout)
		if t := rows[i].UpdatedAt.ToTime(); !t.IsZero() {
			info.UpdateTime = t.Format(roleMenuTimeLayout)
		}
	}
}
