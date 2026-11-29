package auth_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

var (
	ErrUserNotFound       = code.UserNotFound
	ErrInvalidPassword    = code.PasswordIncorrect
	ErrGenerateToken      = code.TokenGenerateFailed
	ErrUsernameExists     = code.UsernameExists
	ErrCreateUserFailed   = code.CreateUserFailed
	ErrHashPasswordFailed = code.PasswordHashFailed
)

// Login 登录方法
// 注意：此方法已由 hertz-contrib/jwt 中间件的 LoginHandler 处理
// 保留此方法仅为兼容生成的 handler 代码
//
// 路由 POST /api/v1/auth/login 的中间件链是 wrapHandler(middleware.LoginHandler())，
// 执行完即 c.Abort()，本函数实际不会被调用。真正的凭据校验在
// biz/middleware/init.go 的 authenticateUser()，users.last_login_at /
// last_login_ip 的回填也在那里完成。
func (s *AuthService) Login(ctx context.Context, c *app.RequestContext, req *auth.LoginReq) (*auth.LoginResp, int) {
	return &auth.LoginResp{}, code.Success
}
