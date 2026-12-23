package middleware

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// 给业务层用的角色判定：与 authorizeAdmin 同一口径（同一份权限缓存、同一个超管判断），
// 业务层不要自己去读 roles.menu 再判断一遍——两处口径一旦分叉，就会出现
// 「接口放行了、业务却说没权限」或者反过来的情况。
//
// 目前的使用方：审批中心（biz/service/approval_service）判断「这一步谁能审」。

// CurrentAdminIdentity 当前请求里管理员 JWT 中间件挂上的身份；没有返回 nil。
// 角色 ID 是接口鉴权（authorizeAdmin）按库里现在的角色写回的那份，与鉴权看到的是同一个角色。
func CurrentAdminIdentity(c *app.RequestContext) *AdminIdentity {
	if c == nil {
		return nil
	}
	v, ok := c.Get(IdentityKeyAdminID)
	if !ok {
		return nil
	}
	id, _ := v.(*AdminIdentity)
	return id
}

// IsSuperAdminRoleID 是否超级管理员角色：只认编码 super_admin 的角色，没分配角色（0）不是。
func IsSuperAdminRoleID(ctx context.Context, roleID int64) bool {
	if roleID <= 0 {
		return false
	}
	return isSuperAdminRole(ctx, roleID)
}

// RoleHasAuthority 角色是否持有某个接口权限点（超管全有；免授权白名单里的人人都有）。
func RoleHasAuthority(ctx context.Context, roleID int64, authority string) bool {
	if IsSuperAdminRoleID(ctx, roleID) {
		return true
	}
	authority = CanonicalAuthority(authority)
	if IsAdminWhitelisted(authority) {
		return true
	}
	return collectAuthorities(ctx, roleID)[authority]
}
