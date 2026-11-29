package middleware

import (
	"context"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"

	"github.com/cloudwego/hertz/pkg/app"
)

func newCtx(method, uri string) *app.RequestContext {
	c := app.NewContext(0)
	c.Request.Header.SetMethod(method)
	c.Request.SetRequestURI(uri)
	return c
}

func TestSetAuthCookieAttributes(t *testing.T) {
	c := newCtx("POST", "/api/v1/auth/login")
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	SetUserAuthCookie(c, "tok.abc", time.Now().Add(2*time.Hour))
	raw := string(c.Response.Header.Peek("Set-Cookie"))
	for _, want := range []string{UserAuthCookie + "=tok.abc", "HttpOnly", "Secure", "SameSite=Lax", "path=/", "max-age="} {
		if !strings.Contains(strings.ToLower(raw), strings.ToLower(want)) {
			t.Fatalf("Set-Cookie 缺 %q: %s", want, raw)
		}
	}
	// 明文直连（本地开发）不能带 Secure，否则浏览器直接丢弃
	c2 := newCtx("POST", "/api/v1/auth/login")
	SetUserAuthCookie(c2, "tok.abc", time.Now().Add(time.Hour))
	if strings.Contains(strings.ToLower(string(c2.Response.Header.Peek("Set-Cookie"))), "secure") {
		t.Fatal("http 直连不应带 Secure")
	}
	c3 := newCtx("POST", "/api/v1/auth/logout")
	ClearUserAuthCookie(c3)
	got := strings.ToLower(string(c3.Response.Header.Peek("Set-Cookie")))
	if !strings.Contains(got, UserAuthCookie+"=") || !(strings.Contains(got, "max-age=0") || strings.Contains(got, "expires=")) {
		t.Fatalf("用户登出应下发过期的用户 Cookie: %s", got)
	}
	if strings.Contains(got, AdminAuthCookie) {
		t.Fatalf("用户登出不能动管理员 Cookie: %s", got)
	}
	c4 := newCtx("POST", "/api/v1/admin/logout")
	ClearAdminAuthCookie(c4)
	if got := strings.ToLower(string(c4.Response.Header.Peek("Set-Cookie"))); !strings.Contains(got, AdminAuthCookie+"=") || strings.Contains(got, UserAuthCookie) {
		t.Fatalf("管理员登出只清管理员 Cookie: %s", got)
	}
}

func TestCookieCSRFGuard(t *testing.T) {
	run := func(method string, cookie, authHeader, xrw string) int {
		c := newCtx(method, "/api/v1/orders")
		if cookie != "" {
			c.Request.Header.SetCookie(UserAuthCookie, cookie)
		}
		if authHeader != "" {
			c.Request.Header.Set("Authorization", authHeader)
		}
		if xrw != "" {
			c.Request.Header.Set(CSRFHeader, xrw)
		}
		reached := false
		c.SetHandlers(app.HandlersChain{CookieCSRFGuard(), func(context.Context, *app.RequestContext) { reached = true; c.SetStatusCode(200) }})
		c.Next(context.Background())
		if !reached {
			return c.Response.StatusCode()
		}
		return 200
	}
	if got := run("POST", "tok", "", ""); got != 403 {
		t.Fatalf("Cookie 认证的写请求缺 X-Requested-With 应 403，得到 %d", got)
	}
	if got := run("POST", "tok", "", "XMLHttpRequest"); got != 200 {
		t.Fatalf("带头应放行，得到 %d", got)
	}
	if got := run("GET", "tok", "", ""); got != 200 {
		t.Fatalf("GET 只读应放行，得到 %d", got)
	}
	if got := run("POST", "", "", ""); got != 200 {
		t.Fatalf("匿名写请求（网关回调/登录）应放行，得到 %d", got)
	}
	if got := run("POST", "tok", "Bearer x", ""); got != 200 {
		t.Fatalf("带 Authorization 头的 API 客户端不受影响，得到 %d", got)
	}
}

func TestJWTAuthAcceptsCookieToken(t *testing.T) {
	if AuthMiddleware == nil {
		t.Skip("AuthMiddleware 未初始化")
	}
	tokenStr, _, err := AuthMiddleware.TokenGenerator(&entity.User{Id: 778, Username: "cookie_probe"})
	if err != nil {
		t.Fatal(err)
	}
	var seen any
	for _, mw := range []struct {
		name string
		fn   app.HandlerFunc
	}{{"JWTAuth", JWTAuth()}, {"JWTAuthOptional", JWTAuthOptional()}} {
		c := newCtx("GET", "/api/v1/user/me")
		c.Request.Header.SetCookie(UserAuthCookie, tokenStr)
		seen = nil
		c.SetHandlers(app.HandlersChain{mw.fn, func(_ context.Context, cc *app.RequestContext) {
			seen, _ = cc.Get(AuthMiddleware.IdentityKey)
		}})
		c.Next(context.Background())
		if seen == nil {
			t.Fatalf("%s 应能从 Cookie 解析出身份（status=%d）", mw.name, c.Response.StatusCode())
		}
	}
}
