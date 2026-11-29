package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// 令牌改走 HttpOnly Cookie（P-07）。
//
// 之前令牌放在前端 localStorage/sessionStorage，页面上任何一处 XSS 都能把它读走、
// 拿到别处长期使用。改成 HttpOnly Cookie 后脚本读不到令牌；令牌本身不变，
// 还是同一套 JWT + jti 黑名单，只是**运输方式**换了：
//
//   - 登录 / 刷新 / OAuth 登录成功时服务端 Set-Cookie；响应体里仍返回 token，
//     给非浏览器客户端（脚本、移动端）用，浏览器前端不再落盘。
//   - 鉴权中间件 TokenLookup 同时认 Authorization 头和 Cookie（头优先），
//     API 客户端行为不变。
//   - 用户与管理员用两个不同名字的 Cookie：同一浏览器里两种身份可以并存，
//     不会像共享 localStorage 键那样互相覆盖。
//
// Cookie 带来的新风险是 CSRF：浏览器会自动带上 Cookie，跨站页面发起的表单
// 提交/请求也会带。两道防线：SameSite=Lax（跨站的 POST 不带 Cookie）；
// CookieCSRFGuard 要求凡是**靠 Cookie** 认证的写请求必须带自定义头
// X-Requested-With（跨站请求加不了自定义头——会先撞 CORS 预检，而本服务不开 CORS）。

const (
	// UserAuthCookie 用户令牌 Cookie 名
	UserAuthCookie = "smart_user_token"
	// AdminAuthCookie 管理员令牌 Cookie 名
	AdminAuthCookie = "smart_admin_token"
	// CSRFHeader 靠 Cookie 认证的写请求必须带的头（值固定 XMLHttpRequest，前端 axios/fetch 统一加）
	CSRFHeader = "X-Requested-With"
)

// SetUserAuthCookie 登录/刷新成功后下发用户令牌 Cookie。
func SetUserAuthCookie(c *app.RequestContext, token string, expire time.Time) {
	setAuthCookie(c, UserAuthCookie, token, expire)
}

// SetAdminAuthCookie 管理员登录成功后下发管理员令牌 Cookie。
func SetAdminAuthCookie(c *app.RequestContext, token string, expire time.Time) {
	setAuthCookie(c, AdminAuthCookie, token, expire)
}

// ClearUserAuthCookie / ClearAdminAuthCookie 登出时只清**自己那份** Cookie。
// 管理员与普通用户是两个独立会话（两个 Cookie），同一浏览器里可以并存；
// 用户登出把管理员 Cookie 一起清掉，等于在另一个标签页里把后台踢下线。
func ClearUserAuthCookie(c *app.RequestContext)  { clearAuthCookie(c, UserAuthCookie) }
func ClearAdminAuthCookie(c *app.RequestContext) { clearAuthCookie(c, AdminAuthCookie) }

func clearAuthCookie(c *app.RequestContext, name string) {
	c.SetCookie(name, "", -1, "/", "", protocol.CookieSameSiteLaxMode, requestIsHTTPS(c), true)
}

func setAuthCookie(c *app.RequestContext, name, token string, expire time.Time) {
	if token == "" {
		return
	}
	maxAge := int(time.Until(expire).Seconds())
	if maxAge <= 0 {
		// 过期时间缺失/异常时给一个会话级 Cookie（MaxAge=0 = 浏览器关闭即失效），
		// 令牌自己的 exp 仍然生效，不会因此变长
		maxAge = 0
	}
	// Secure 按本次请求的协议判断：生产在 TLS 终结的 nginx/CDN 后面，
	// 后端看到的是 X-Forwarded-Proto: https；本地 http 直连时不加 Secure，
	// 否则浏览器直接丢弃 Cookie，本地开发根本登不上。
	c.SetCookie(name, token, maxAge, "/", "", protocol.CookieSameSiteLaxMode, requestIsHTTPS(c), true)
}

// OAuthNonceCookie 第三方 OAuth 登录的 state 绑定 Cookie。
//
// state 签名 + 过期 + 一次性只证明"这段 state 是我们签的"，不证明"是这个浏览器
// 发起的"：攻击者拿自己的一段 state + 自己的授权码构造回调地址给受害者点，
// 受害者就会登进攻击者账号（登录 CSRF）。把 nonce 同时放进发起方的 HttpOnly
// Cookie，回调时二者必须相同，跨浏览器拼装的回调就对不上。
//
// Path 限定在 OAuth 路由前缀下，其它请求不会带；10 分钟与 state 有效期一致。
// SameSite=Lax：第三方授权页跳回来是顶层 GET 导航，Lax 会带。
const (
	OAuthNonceCookie = "smart_oauth_nonce"
	oauthNonceMaxAge = 600
	oauthNoncePath   = "/api/v1/auth/oauth"
)

// SetOAuthNonceCookie 生成授权 URL 时下发。
func SetOAuthNonceCookie(c *app.RequestContext, nonce string) {
	if nonce == "" {
		return
	}
	c.SetCookie(OAuthNonceCookie, nonce, oauthNonceMaxAge, oauthNoncePath, "", protocol.CookieSameSiteLaxMode, requestIsHTTPS(c), true)
}

// ClearOAuthNonceCookie 回调处理完（无论成败）即清掉，一段 nonce 只陪一次授权。
func ClearOAuthNonceCookie(c *app.RequestContext) {
	c.SetCookie(OAuthNonceCookie, "", -1, oauthNoncePath, "", protocol.CookieSameSiteLaxMode, requestIsHTTPS(c), true)
}

// requestIsHTTPS 反代声明的协议优先（nginx 无条件覆写 X-Forwarded-Proto，客户端伪造不到后端）。
func requestIsHTTPS(c *app.RequestContext) bool {
	if p := strings.ToLower(strings.TrimSpace(string(c.GetHeader("X-Forwarded-Proto")))); p != "" {
		return p == "https"
	}
	return strings.EqualFold(string(c.URI().Scheme()), "https")
}

// AuthCookieToken 读取某个令牌 Cookie；给手工解析令牌的中间件（JWTAuthOptional）用。
func AuthCookieToken(c *app.RequestContext, name string) string {
	return strings.TrimSpace(string(c.Cookie(name)))
}

// CookieCSRFGuard 只对"靠 Cookie 认证的写请求"生效：
//   - 请求带 Authorization 头 → 不是 Cookie 认证，放行（API 客户端、CSRF 不可能伪造这个头）
//   - GET/HEAD/OPTIONS → 只读，放行
//   - 两个令牌 Cookie 都没有 → 匿名请求，放行（网关回调、注册、登录都在这里）
//   - 其余：必须带 X-Requested-With，否则 403
//
// 注册成全局中间件（internal/server/hertz/server.go），在路由匹配之前跑。
func CookieCSRFGuard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		switch string(c.Method()) {
		case consts.MethodGet, consts.MethodHead, consts.MethodOptions:
			c.Next(ctx)
			return
		}
		if len(c.GetHeader("Authorization")) > 0 {
			c.Next(ctx)
			return
		}
		if AuthCookieToken(c, UserAuthCookie) == "" && AuthCookieToken(c, AdminAuthCookie) == "" {
			c.Next(ctx)
			return
		}
		if strings.TrimSpace(string(c.GetHeader(CSRFHeader))) == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, map[string]any{
				"code":    code.ForbiddenAccess,
				"success": false,
				"message": "missing " + CSRFHeader + " header on cookie-authenticated request",
			})
			return
		}
		c.Next(ctx)
	}
}
