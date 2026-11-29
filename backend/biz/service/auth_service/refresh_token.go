package auth_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// RefreshToken 刷新令牌方法
// 注意：此方法已由 hertz-contrib/jwt 中间件的 RefreshHandler 处理
// 保留此方法仅为兼容生成的 handler 代码
func (s *AuthService) RefreshToken(ctx context.Context, c *app.RequestContext, req *auth.RefreshTokenReq) (*auth.RefreshTokenResp, int) {
	return &auth.RefreshTokenResp{}, code.Success
}
