package middleware

import (
	"context"
	"net/http"
	"strconv"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	hertzI18n "github.com/hertz-contrib/i18n"
)

// Authorizator 返回 false 时，JWT 库一律报 ErrForbidden，分不出两种完全不同的情况：
//
//   - 登录有效，但这个账号没有这条接口的权限点 → HTTP 403 + code 30004。
//     前端照常停在页面上，只提示"没有权限"（后台自动发的请求静默忽略）。
//   - 这张令牌已经不能用了：被吊销（登出 / 强制下线）、签发于改密之前、令牌类型不对
//     → 仍是 HTTP 401，前端据此登出。这几种在 Authorizator 里判，但本质是"登录失效"，
//     回 403 的话前端不会登出，人会卡在一个所有接口都报"没有权限"的死会话里。
//
// Authorizator 判成第二种时调 denySession 打个标，响应处理器据此分流。
const authDenySessionKey = "auth_deny_session"

// denySession 记下"拒绝原因是令牌失效"，并返回 false 供 Authorizator 直接 return。
func denySession(c *app.RequestContext) bool {
	c.Set(authDenySessionKey, true)
	return false
}

// deniedForSession 本次 ErrForbidden 是否来自令牌失效（而不是权限点不足）。
func deniedForSession(c *app.RequestContext) bool {
	v, ok := c.Get(authDenySessionKey)
	return ok && v == true
}

// permissionDeniedResponse 登录有效但没有权限：HTTP 403，body code 30004。
//
// 这是"业务错误一律 HTTP 200"的例外，和 401 一样属于认证授权层的状态码：
// 前端拦截器只把 401 当登录失效，403 不登出。
func permissionDeniedResponse(ctx context.Context, c *app.RequestContext) {
	c.JSON(http.StatusForbidden, utils.ApiResult{
		Code:    code.PermissionDenied,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.PermissionDenied)),
	})
}

// sessionInvalidMessage 令牌失效（吊销 / 改密作废）时给人看的话：直接让人重新登录。
func sessionInvalidMessage(ctx context.Context) string {
	return hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.TokenExpired))
}
