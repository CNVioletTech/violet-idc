package user

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/user_service"
	"Printf/backend_template/biz/utils"

	"github.com/cloudwego/hertz/pkg/app"
)

// Me GET /api/v1/user/me —— 当前登录用户的轻量信息。
//
// 给营销官网用的：官网是一堆纯静态页，没有前端框架的全局状态，每个页面
// 都要自己 fetch 一次才知道"当前有没有登录、叫什么、余额多少"。此前没有
// 这样一个端点，官网只能去调 /api/v1/admin/users/:id 之类的管理端接口
// （拿不到权限）或者干脆不显示登录态。
//
// 响应字段是白名单，见 user_service.Me 的注释 —— 这个接口的响应会散落到
// 各种静态页里，不能带任何证件号/密码哈希/令牌类字段。
//
// @Summary 当前登录用户信息
// @router /api/v1/user/me [GET]
// @Tags user
// @Produce json
// @Success 200 {object} utils.ApiResult{data=user_service.Me} "成功返回"
func Me(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return
	}
	// 租户身份走 TenantResolver 注入的上下文（子账号成员也能正确解析到
	// 所属团队的租户），不在 service 里按 tenants.user_id 直查。
	resp, ret := user_service.Get().Me(ctx, userID, middleware.TenantIDFromRequest(c))
	utils.Ok(ctx, c, ret, resp)
}
