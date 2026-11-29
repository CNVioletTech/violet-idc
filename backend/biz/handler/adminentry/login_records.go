package adminentry

import (
	"context"

	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// MyLoginRecords GET /api/v1/admin/profile/login-records —— 管理员个人中心「最近登录记录」。
//
// 免菜单权限（middleware.adminAuthWhitelist）：看自己的登录记录是安全自查的基本能力，
// 没有「登录日志」权限的管理员也该能发现自己的账号被人登过。只返回本人的，最近 20 条。
func MyLoginRecords(ctx context.Context, c *app.RequestContext) {
	adminID := utils.CurrentAdminID(c)
	if adminID <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	list, err := login_audit_service.ListOwnAdminRecords(ctx, adminID)
	if err != nil {
		hlog.CtxErrorf(ctx, "admin login records: query failed adminId=%d: %v", adminID, err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, list)
}
