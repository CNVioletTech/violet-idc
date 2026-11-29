package auth

import (
	"context"

	"Printf/backend_template/biz/service/auth_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ContactlessUsers GET /api/v1/admin/auth/contactless-users ——
// 后台「登录注册设置」关闭账号密码登录前的提醒：有多少账号既没绑手机号也没绑邮箱，
// 关掉之后就再也登不进来（绑了第三方登录的单列，它们还能走第三方）。
func ContactlessUsers(ctx context.Context, c *app.RequestContext) {
	st, ret := auth_service.CountContactlessUsers(ctx)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.QuerySuccess, st)
}
