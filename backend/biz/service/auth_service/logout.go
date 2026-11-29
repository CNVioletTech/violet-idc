package auth_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// Logout 客户登出。
//
// 真正把令牌作废的动作在 middleware.RevokeCurrentToken：JWT 是自包含的，
// 不写吊销黑名单的话「登出」只是前端把字符串删了，令牌在到期前照样能用。
//
// 注意路由装配（biz/router/auth/middleware.go）里 _logoutMw 用 wrapHandler
// 包了 middleware.LogoutHandler() 并 c.Abort()，所以正常情况下本函数不会被执行，
// 吊销由那条路径完成。这里同样调用一次是为了：路由若改回直连本 handler，
// 登出不会静默退化成空操作。RevokeJTI 对同一个 jti 重复调用是幂等的。
func (s *AuthService) Logout(ctx context.Context, c *app.RequestContext, req *auth.LogoutReq) (*auth.CommonResp, int) {
	middleware.RevokeCurrentToken(ctx, c)
	return &auth.CommonResp{}, code.LogoutSuccess
}
