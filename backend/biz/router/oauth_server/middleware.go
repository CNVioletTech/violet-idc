package oauth_server

import (
	"Printf/backend_template/biz/middleware"

	"github.com/cloudwego/hertz/pkg/app"
)

func rootMw() []app.HandlerFunc {
	return nil
}

func _apiMw() []app.HandlerFunc {
	return nil
}

func _v1Mw() []app.HandlerFunc {
	return nil
}

func _oauthMw() []app.HandlerFunc {
	return nil
}

func _getauthorizeinfoMw() []app.HandlerFunc {
	return nil
}

func _approveauthorizeMw() []app.HandlerFunc {
	return []app.HandlerFunc{middleware.JWTAuth()}
}

func _exchangetokenMw() []app.HandlerFunc {
	// 令牌端点必须限流：client_secret 与授权码都在这里被验证，
	// 不限流等于给攻击者一个无限次的离线爆破入口（还不留登录审计）。
	// 复用登录限流器（IP + 路由分桶），与登录桶互不干扰。
	return []app.HandlerFunc{middleware.LoginRateLimit()}
}

func _getuserinfoMw() []app.HandlerFunc {
	return []app.HandlerFunc{middleware.OAuthBearerAuth()}
}

func _revoketokenMw() []app.HandlerFunc {
	// 匿名可调且校验 client_secret，与 /token 同属凭据猜测面，挂同一个限流
	return []app.HandlerFunc{middleware.LoginRateLimit()}
}
