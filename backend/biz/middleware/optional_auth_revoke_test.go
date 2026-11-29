package middleware

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/hertz-contrib/jwt"
)

// TestOptionalRejectsRevoked 防回归：JWTAuthOptional 必须自己跑吊销检查。
//
// 吊销/改密两道闸写在 authorizeUser（Authorizator）里，而 Authorizator 只有
// 库的 MiddlewareFunc 会调。JWTAuthOptional 是手工解析令牌的另一条路径，
// 挂着它的路由组覆盖了订单/支付/账单/资产(含提现)/购物车/实例等整个资金面 ——
// 这条一旦回归，登出、强制下线、改密作废在那些路由上会全部失效。
func TestOptionalRejectsRevoked(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	t.Cleanup(globals.Close)
	if err := InitJWTMiddleware(); err != nil {
		t.Fatalf("init jwt: %v", err)
	}
	ctx := context.Background()
	// 用真实存在的启用账号：鉴权路径会按账号状态再判一次（subject_active.go），
	// 库里不存在的 id 现在本来就该当匿名处理。
	userID := newRefreshTestUser(t, ctx)
	tokenStr, _, err := AuthMiddleware.TokenGenerator(&entity.User{Id: userID, Username: "revoke_probe"})
	if err != nil {
		t.Fatalf("gen: %v", err)
	}
	run := func() any {
		c := app.NewContext(0)
		c.Request.Header.SetMethod("GET")
		c.Request.SetRequestURI("/api/v1/asset-accounts")
		c.Request.Header.Set("Authorization", "Bearer "+tokenStr)
		var seen any
		c.SetHandlers(app.HandlersChain{JWTAuthOptional(), func(hctx context.Context, cc *app.RequestContext) {
			seen, _ = cc.Get(AuthMiddleware.IdentityKey)
			// 下游 handler 的常规动作：读 claims。吊销分支若把 JWT_PAYLOAD 置成 nil
			// 而不是删掉，这里会 panic（interface {} is nil, not jwt.MapClaims）。
			_ = jwt.ExtractClaims(hctx, cc)
		}})
		c.Next(ctx)
		_ = protocol.Response{}
		return seen
	}
	if got := run(); got == nil {
		t.Fatalf("未吊销时应能解析出身份")
	}
	tok, err := AuthMiddleware.ParseTokenString(tokenStr)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	jti, _ := jwt.ExtractClaimsFromToken(tok)["jti"].(string)
	if jti == "" {
		t.Fatalf("令牌里没有 jti，无法验证吊销")
	}
	RevokeJTI(ctx, jti, time.Now().Add(time.Hour))
	if got := run(); got != nil {
		t.Fatalf("吊销后仍解析出身份 %v —— JWTAuthOptional 未跑吊销检查", got)
	}
}
