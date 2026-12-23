package middleware

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/code"
	i18nutil "Printf/backend_template/pkg/i18n"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"github.com/hertz-contrib/jwt"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"golang.org/x/text/language"
)

// 冒烟 B-02 的护栏：受限管理员登录后，工作台自动拉的十几个接口里只要有一个没权限，
// 原来回的是 HTTP 401 + "权限不足"，前端拦截器把它当登录失效直接登出，人根本进不了后台。
// 约定：登录有效但没有权限点 → 403 + 30004；令牌过期 / 吊销 / 改密作废 → 仍是 401。
func TestAdminAuthForbiddenVs401(t *testing.T) {
	const (
		limitedRole = int64(990001)
		superRole   = int64(8)
	)
	prevCfg, prevCache := globals.Cfg, globals.CacheClient
	t.Cleanup(func() {
		globals.Cfg, globals.CacheClient = prevCfg, prevCache
		InvalidateCachedAuthorities(limitedRole)
		InvalidateCachedAuthorities(superRole)
	})
	cfg := &config.Config{}
	cfg.Security.JWT.Secret = "forbidden-test-user-secret"
	cfg.Security.JWT.AdminSecret = "forbidden-test-admin-secret"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
	globals.Cfg = cfg
	globals.CacheClient = cache.NewMemory("forbidden-test:", time.Minute)
	if err := InitAdminJWTMiddleware(); err != nil {
		t.Fatalf("init admin jwt: %v", err)
	}
	// 角色权限直接种进缓存，不碰数据库：只有工单列表这一个权限点
	SetCachedAuthorities(limitedRole, map[string]bool{"admin:tickets:get": true})
	// 超管按角色编码认；这里不碰库，直接种上「编码是 super_admin」的缓存标记
	SetCachedAuthorities(superRole, map[string]bool{"__super_admin__": true})

	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath:         root,
		AcceptLanguage:   []language.Tag{language.Chinese, language.English},
		DefaultLanguage:  language.Chinese,
		FormatBundleFile: "json",
		UnmarshalFunc:    sonic.Unmarshal,
		Loader:           hertzI18n.LoaderFunc(loader),
	})))
	ok := func(ctx context.Context, c *app.RequestContext) { c.JSON(200, map[string]any{"code": 0}) }
	g := r.Group("/api/v1/admin", AdminJWTAuth())
	g.GET("/tickets", ok)
	g.GET("/orders", ok)
	g.GET("/messages/unread-count", ok)

	tok := func(role int64) string {
		s, _, err := GenerateAdminToken(&entity.Admin{Id: 4242, Username: "smoke_sub_admin", RoleId: zeronull.Int8(role)})
		if err != nil {
			t.Fatalf("gen token: %v", err)
		}
		return s
	}
	call := func(path, token string) (int, map[string]any) {
		hdr := []ut.Header{}
		if token != "" {
			hdr = append(hdr, ut.Header{Key: "Authorization", Value: "Bearer " + token})
		}
		resp := ut.PerformRequest(r, "GET", path, nil, hdr...).Result()
		var body map[string]any
		_ = sonic.Unmarshal(resp.Body(), &body)
		return resp.StatusCode(), body
	}
	codeOf := func(b map[string]any) int {
		f, _ := b["code"].(float64)
		return int(f)
	}

	limited := tok(limitedRole)

	t.Run("有权限点放行", func(t *testing.T) {
		if st, b := call("/api/v1/admin/tickets", limited); st != 200 || codeOf(b) != 0 {
			t.Fatalf("want 200/0, got %d %v", st, b)
		}
	})

	t.Run("没有权限点回403+30004", func(t *testing.T) {
		st, b := call("/api/v1/admin/orders", limited)
		if st != 403 || codeOf(b) != code.PermissionDenied {
			t.Fatalf("want 403/%d, got %d %v", code.PermissionDenied, st, b)
		}
		if b["success"] != false || b["message"] != "权限不足" {
			t.Fatalf("body 不符合约定: %v", b)
		}
	})

	t.Run("铃铛未读数免权限", func(t *testing.T) {
		if st, b := call("/api/v1/admin/messages/unread-count", limited); st != 200 || codeOf(b) != 0 {
			t.Fatalf("want 200/0, got %d %v", st, b)
		}
	})

	t.Run("缺令牌仍是401", func(t *testing.T) {
		if st, b := call("/api/v1/admin/orders", ""); st != 401 || codeOf(b) != 401 {
			t.Fatalf("want 401/401, got %d %v", st, b)
		}
	})

	t.Run("令牌过期仍是401", func(t *testing.T) {
		prev := AdminAuthMiddleware.TimeFunc
		AdminAuthMiddleware.TimeFunc = func() time.Time { return time.Now().Add(-2 * time.Hour) }
		expired := tok(limitedRole)
		AdminAuthMiddleware.TimeFunc = prev
		if st, b := call("/api/v1/admin/tickets", expired); st != 401 || codeOf(b) != 401 {
			t.Fatalf("want 401/401, got %d %v", st, b)
		}
	})

	t.Run("吊销后仍是401", func(t *testing.T) {
		revoked := tok(limitedRole)
		parsed, err := AdminAuthMiddleware.ParseTokenString(revoked)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		jti, _ := jwt.ExtractClaimsFromToken(parsed)[IdentityKeyJTI].(string)
		RevokeJTI(context.Background(), jti, time.Now().Add(time.Hour))
		// 有权限和没权限的接口都必须是 401：吊销是登录失效，不是没权限
		for _, p := range []string{"/api/v1/admin/tickets", "/api/v1/admin/orders"} {
			if st, b := call(p, revoked); st != 401 || codeOf(b) != 401 {
				t.Fatalf("%s: want 401/401, got %d %v", p, st, b)
			}
		}
	})

	t.Run("改密作废仍是401", func(t *testing.T) {
		old := tok(limitedRole)
		MarkPasswordChanged(context.Background(), SubjectAdmin, 4242)
		t.Cleanup(func() {
			_ = globals.CacheClient.Del(context.Background(), pwdChangedKey(SubjectAdmin, 4242))
		})
		if st, b := call("/api/v1/admin/orders", old); st != 401 || codeOf(b) != 401 {
			t.Fatalf("want 401/401, got %d %v", st, b)
		}
	})

	t.Run("超管不受影响", func(t *testing.T) {
		if st, b := call("/api/v1/admin/orders", tok(superRole)); st != 200 || codeOf(b) != 0 {
			t.Fatalf("want 200/0, got %d %v", st, b)
		}
	})
}

// 用户端的 Authorizator 只判令牌失效（吊销 / 改密），没有权限点这一说：
// 403 分流不能把它们误判成"没权限"，否则被强制下线的人不会被登出。
func TestUserAuthRevokedStays401(t *testing.T) {
	prevCfg, prevCache := globals.Cfg, globals.CacheClient
	t.Cleanup(func() { globals.Cfg, globals.CacheClient = prevCfg, prevCache })
	cfg := &config.Config{}
	cfg.Security.JWT.Secret = "forbidden-test-user-secret"
	cfg.Security.JWT.AdminSecret = "forbidden-test-admin-secret"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
	globals.Cfg = cfg
	globals.CacheClient = cache.NewMemory("forbidden-test-user:", time.Minute)
	if err := InitJWTMiddleware(); err != nil {
		t.Fatalf("init jwt: %v", err)
	}
	r := route.NewEngine(hzconfig.NewOptions(nil))
	r.GET("/api/v1/user/me", JWTAuth(), func(ctx context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]any{"code": 0})
	})
	tokenStr, _, err := AuthMiddleware.TokenGenerator(&entity.User{Id: 5151, Username: "revoke_probe"})
	if err != nil {
		t.Fatalf("gen: %v", err)
	}
	get := func() int {
		return ut.PerformRequest(r, "GET", "/api/v1/user/me", nil,
			ut.Header{Key: "Authorization", Value: "Bearer " + tokenStr}).Result().StatusCode()
	}
	if st := get(); st != 200 {
		t.Fatalf("未吊销应 200, got %d", st)
	}
	parsed, err := AuthMiddleware.ParseTokenString(tokenStr)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	jti, _ := jwt.ExtractClaimsFromToken(parsed)[IdentityKeyJTI].(string)
	RevokeJTI(context.Background(), jti, time.Now().Add(time.Hour))
	if st := get(); st != 401 {
		t.Fatalf("吊销后应 401（登录失效），got %d", st)
	}
}
