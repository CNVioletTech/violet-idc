package admin_user_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_user"
)

const adminUserTimeLayout = "2006-01-02 15:04:05"

// fillAdminUserInfo 回填 utils.Copy 拷不过去的用户字段。
//
// created_at→create_time、updated_at→update_time 两对名字不同，泛型拷贝按字段名
// 配对直接丢弃：库里 created_at 有值而拷出来的 CreateTime 是空串，
// 用户详情的「注册时间」拿不到。
//
// deleted 不在这里补：users 的仓储层每条查询都带 deleted_at IS NULL，
// 返回的行必然未删除，deleted 恒 false 本身就是对的。
func fillAdminUserInfo(info *admin_user.UserInfo, row *entity.User) {
	if info == nil || row == nil {
		return
	}
	info.CreateTime = row.CreatedAt.ToTime().Format(adminUserTimeLayout)
	if t := row.UpdatedAt.ToTime(); !t.IsZero() {
		info.UpdateTime = t.Format(adminUserTimeLayout)
	}
}
