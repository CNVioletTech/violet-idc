package admin_menu_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_menu"
)

const menuTimeLayout = "2006-01-02 15:04:05"

// fillMenuTimes 回填菜单的创建/更新时间。
//
// entity 的 CreatedAt/UpdatedAt 与 proto 的 CreateTime/UpdateTime 名字不同，
// 泛型拷贝静默丢弃：实测库里 created_at 有值而接口返回 createTime=""。
func fillMenuTimes(info *admin_menu.MenuInfo, row *entity.Menu) {
	if info == nil || row == nil {
		return
	}
	info.CreateTime = row.CreatedAt.ToTime().Format(menuTimeLayout)
	if t := row.UpdatedAt.ToTime(); !t.IsZero() {
		info.UpdateTime = t.Format(menuTimeLayout)
	}
}

func fillMenuTimesList(infos []*admin_menu.MenuInfo, rows []entity.Menu) {
	if len(infos) != len(rows) {
		return
	}
	for i, info := range infos {
		fillMenuTimes(info, &rows[i])
	}
}
