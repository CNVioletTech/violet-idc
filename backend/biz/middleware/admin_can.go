package middleware

import (
	"context"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminCan 当前管理员是否拥有某个接口权限点（超管恒为 true）。
//
// AdminJWTAuth 只校验"这条路由"的权限点；同一个接口里还要按别的权限点
// 细分（全局搜索按结果类型过滤、附件下载要求同时能看工单详情）时用它。
// authority 取值与 PathToAuthority 的输出一致，例如 "admin:tickets:get"。
// 判定口径与 authorizeAdmin 完全相同：角色快照 + 5 分钟缓存。
func AdminCan(ctx context.Context, c *app.RequestContext, authority string) bool {
	identity, ok := GetAdminFromContext(c)
	if !ok || identity == nil || identity.AdminID <= 0 {
		return false
	}
	if globals.Cfg != nil && identity.RoleID == globals.Cfg.Security.SuperAdminRoleID {
		return true
	}
	if isSuperAdminRole(ctx, identity.RoleID) {
		return true
	}
	authority = CanonicalAuthority(authority)
	if IsAdminWhitelisted(authority) {
		return true
	}
	return collectAuthorities(ctx, identity.RoleID)[authority]
}
