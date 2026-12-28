package middleware

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/i18n"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

// 「这个标签页以为自己是谁」的比对（#124 webc2-01、weba3-11）。
//
// 登录态在 Cookie 里，整个浏览器共用一份。另一个标签页换了账号登录以后，先开着的标签页并不知道：
// 页面上还是原来那个人，点下去的操作却记到了新登录的人头上。
// 控制台每个请求带上 X-Smart-Actor: user:<用户编号> 或 admin:<管理员编号>，这里拿它和对应那个 Cookie 里的人比，
// 不是同一个就拒绝（HTTP 409 + ActorMismatch），什么都不执行；页面收到后整页重进。
//
// 只在「明确对不上」时拦，其余一律照旧：
//   - 没带这个头：升级前就开着的页面、开放接口、小程序、脚本；
//   - 带了 Authorization 头：身份不来自 Cookie；
//   - 头的写法不认得：宁可不拦，不把它当成一道鉴权；
//   - 对应的 Cookie 没有、过期、验不过：后面的鉴权照常按「没登录」处理（回登录页），不在这里抢着答。
//
// 用户和管理员是两个 Cookie，可以并存：头里写的是哪一种就只比哪一种，另一种不看。
// 用用户编号比，不用租户编号：主账号和子账号是同一个租户、不同的人。
// 读请求也比：不然旧标签页切回来，会把新账号的数据画在旧账号的页面里。
const (
	// ActorHeader 请求头：这个标签页以为自己是谁
	ActorHeader = "X-Smart-Actor"
	// ActorMismatchHeader 被拒时响应上的标记：下载这类不按 JSON 读响应的请求靠它认出来
	ActorMismatchHeader = "X-Smart-Actor-Mismatch"
)

// ActorGuard 注册成全局中间件（internal/server/hertz/server.go），在路由匹配之前跑。
func ActorGuard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if !actorMismatch(c) {
			c.Next(ctx)
			return
		}
		c.Header(ActorMismatchHeader, "1")
		c.AbortWithStatusJSON(http.StatusConflict, map[string]any{
			"code":    code.ActorMismatch,
			"success": false,
			"message": i18n.T(i18n.FromContext(ctx), strconv.Itoa(code.ActorMismatch), nil),
		})
	}
}

// actorMismatch 请求自报的身份和 Cookie 里登录着的人是不是明确对不上。拿不准的都算对得上。
func actorMismatch(c *app.RequestContext) bool {
	raw := strings.TrimSpace(string(c.GetHeader(ActorHeader)))
	if raw == "" || len(c.GetHeader("Authorization")) > 0 {
		return false
	}
	kind, idText, found := strings.Cut(raw, ":")
	want, err := strconv.ParseInt(strings.TrimSpace(idText), 10, 64)
	if !found || err != nil || want <= 0 {
		return false
	}
	var got int64
	switch strings.TrimSpace(kind) {
	case TokenTypeUser:
		got = cookieSubjectID(AuthMiddleware, c, UserAuthCookie, IdentityKeyUserID)
	case TokenTypeAdmin:
		got = cookieSubjectID(AdminAuthMiddleware, c, AdminAuthCookie, IdentityKeyAdminID)
	}
	return got > 0 && got != want
}

// cookieSubjectID 某个登录 Cookie 里的人的编号；没有 Cookie、令牌过期或验不过时是 0。
// 只验签名和有效期、读声明，不查库：吊销、禁用这些仍由后面的鉴权判断。
func cookieSubjectID(mw *jwt.HertzJWTMiddleware, c *app.RequestContext, cookie, claim string) int64 {
	if mw == nil {
		return 0
	}
	token := AuthCookieToken(c, cookie)
	if token == "" {
		return 0
	}
	tok, err := mw.ParseTokenString(token)
	if err != nil || tok == nil || !tok.Valid {
		return 0
	}
	id, _ := jwt.ExtractClaimsFromToken(tok)[claim].(float64)
	return int64(id)
}
