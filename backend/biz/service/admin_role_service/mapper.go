package admin_role_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_role"
)

const roleTimeLayout = "2006-01-02 15:04:05"

// toRoleInfo 把角色实体映射成响应结构。
//
// 不能用 utils.Copy：id→role_id、code→role_code、name→role_name、
// created_at→create_time 全都名字不同，泛型拷贝按字段名配对时一个都填不上。
// 列表接口原本内联写了一份、详情接口漏了，于是 GET /admin/role/:roleId
// 实测返回 roleId=0、roleCode=""、roleName=""（库里是 4/super_admin/超级管理员）。
// 抽成一份共用，避免以后再出现「列表对了详情没对」。
func toRoleInfo(role *entity.Role) *admin_role.RoleInfo {
	if role == nil {
		return nil
	}
	return &admin_role.RoleInfo{
		RoleId:     role.Id,
		RoleCode:   role.Code,
		RoleName:   role.Name,
		Comments:   string(role.Comments),
		Deleted:    role.Deleted,
		TenantId:   role.TenantId,
		CreateTime: role.CreatedAt.ToTime().Format(roleTimeLayout),
		UpdateTime: role.UpdatedAt.ToTime().Format(roleTimeLayout),
	}
}
