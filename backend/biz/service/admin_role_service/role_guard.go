package admin_role_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// isReservedRoleCode 是不是超管角色的编码。认超管只看这个编码，所以它只能由系统自己建一次：
// 不能新建、不能把别的角色改成它、也不能把它改掉或删掉——超管自己来也不行。
// 大小写和首尾空格不一样的也不收：鉴权不认它们，但在角色列表里看着就是超管，容易误会。
func isReservedRoleCode(roleCode string) bool {
	return strings.EqualFold(strings.TrimSpace(roleCode), middleware.SuperAdminRoleCode)
}

// checkRoleEditable 当前管理员能不能动这个角色（改名、改权限、删除）。能动返回 0。
//
// 超管不限。其他人：不能动自己所在的角色；只能动权限不超过自己的角色。
func checkRoleEditable(ctx context.Context, c *app.RequestContext, scope *middleware.AdminScope, role *entity.Role) int {
	if scope.Super {
		return 0
	}
	if role.Id == scope.RoleID {
		hlog.CtxWarnf(ctx, "[ROLE] 拒绝修改自己所在的角色 role=%d by=%d", role.Id, utils.CurrentAdminID(c))
		return code.OwnRoleNotEditable
	}
	if !scope.CoversRole(ctx, role.Id) {
		hlog.CtxWarnf(ctx, "[ROLE] 拒绝修改权限更大的角色 role=%d by=%d", role.Id, utils.CurrentAdminID(c))
		return code.AdminBeyondOwnScope
	}
	return 0
}
