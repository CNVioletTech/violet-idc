// 权限点覆盖测试：每一条 /api/v1/admin/* 路由都必须有对应的权限点。
//
// 背景（这是一次真实事故的护栏）：后台 RBAC 是「路由 → authority → 角色菜单快照」
// 三段式，authorizeAdmin 用 middleware.PathToAuthority(路由模板, 方法) 现算 authority，
// 命中角色快照才放行，super_admin 整体绕过。于是漏种一个权限点的症状不是
// "少一个开关"，而是**该接口对所有非 super_admin 角色永久 403**——而且开发/联调
// 一般拿超管账号，永远碰不到。审计时实际注册了 321 条 admin 路由，
// 而种子里只有 103 个 authority，213 条接口（整块的资产账户、账单、导入导出、
// 官网 CMS、报表、资源池、通知配置、工单回复/指派/关闭、实名审批……）在后台形同不存在。
//
// 本测试把这个不变量钉死：路由表是唯一事实来源，
// tools/seed/seedmenu 的清单必须完全覆盖它（白名单里的自助接口除外）。
//
// 放在 package middleware_test（外部测试包）而不是 middleware：
// 要 import internal/app 拿路由表，而 internal/app 反过来依赖 middleware，
// 同包会构成 import 环。
package middleware_test

import (
	"sort"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	iapp "Printf/backend_template/internal/app"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/tools/seed/seedmenu"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// adminRouteAuthorities 注册全部内置 HTTP 模块，返回
// {authority: "METHOD 路由模板"}（只含 /api/v1/admin/ 前缀的路由）。
//
// 用真实注册结果而不是扫源码：路由是靠 Group 逐层拼出来的，
// 正则扫源码既拼不出前缀，也跟不上以后的重构。
func adminRouteAuthorities(t *testing.T) map[string]string {
	t.Helper()

	// 注册路由要求两个 JWT 中间件已初始化（JWTAuth()/AdminJWTAuth() 未初始化会 panic）。
	// 这里只是为了让 jwt.New 不报 ErrMissingSecretKey，密钥值本身无关紧要 ——
	// 测试全程不签发也不校验任何令牌。
	prevCfg := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prevCfg })
	cfg := &config.Config{}
	cfg.Security.JWT.Secret = "authority-coverage-test-secret"
	cfg.Security.JWT.AdminSecret = "authority-coverage-test-admin-secret"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
	globals.Cfg = cfg

	if err := middleware.InitJWTMiddleware(); err != nil {
		t.Fatalf("初始化用户 JWT 中间件失败: %v", err)
	}
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatalf("初始化管理员 JWT 中间件失败: %v", err)
	}

	// 注册期每条路由都会打一行 [Debug]，五百多行，压掉。
	hlog.SetLevel(hlog.LevelError)

	h := server.New()
	for _, m := range iapp.BuiltinHTTPModules() {
		if m == nil {
			continue
		}
		// 刻意不看 Enabled(cfg)：模块可以按环境关，但只要代码里注册了这条路由，
		// 它就得有权限点。按开关过滤会让"默认关掉的模块"成为漏种的合法借口。
		m.RegisterHTTP(h)
	}

	out := make(map[string]string)
	for _, r := range h.Routes() {
		if !strings.HasPrefix(r.Path, "/api/v1/admin/") {
			continue
		}
		// 别名路由沿用旧权限点（见 middleware.adminAuthorityAliases），按归一后的比
		authority := middleware.CanonicalAuthority(middleware.PathToAuthority(r.Path, r.Method))
		if authority == "" {
			t.Errorf("路由 %s %s 推不出 authority（PathToAuthority 返回空），"+
				"authorizeAdmin 会 fail-closed 拒绝所有非超管", r.Method, r.Path)
			continue
		}
		out[authority] = r.Method + " " + r.Path
	}
	if len(out) == 0 {
		t.Fatal("没有枚举到任何 /api/v1/admin/* 路由，测试本身失效了")
	}
	return out
}

// TestAdminRoutesHaveSeededAuthority 每条 admin 路由都要么有种子权限点、要么在白名单里。
func TestAdminRoutesHaveSeededAuthority(t *testing.T) {
	routes := adminRouteAuthorities(t)

	seeded := make(map[string]bool, len(seedmenu.AdminMenus()))
	for _, m := range seedmenu.AdminMenus() {
		seeded[m.Authority] = true
	}

	var missing []string
	for authority, route := range routes {
		if seeded[authority] {
			continue
		}
		// 白名单里的是"任何已登录管理员都必须能用"的自助接口
		// （登录/登出/查自己/改自己密码/TOTP），authorizeAdmin 直接放行，不需要权限点。
		if middleware.IsAdminWhitelisted(authority) {
			continue
		}
		missing = append(missing, authority+"\t("+route+")")
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("有 %d 条 /api/v1/admin/* 路由没有对应的权限点，"+
			"非 super_admin 角色访问会永久 403。\n"+
			"修复：在 tools/seed/seedmenu/menus.go 的 moduleOps 里补上同名 authority "+
			"（或确认它属于自助接口，登记到 middleware.adminAuthWhitelist）。\n%s",
			len(missing), strings.Join(missing, "\n"))
	}
}

// TestSeededAuthoritiesMatchRoutes 反向：种子里不该有对不上任何路由的权限点。
//
// 对不上的权限点是纯噪音：它会出现在角色授权树里让人勾选，勾了也不会放行任何接口
// （多半是路由改过而清单没跟着改），而真正该授权的那条反倒没得勾。
func TestSeededAuthoritiesMatchRoutes(t *testing.T) {
	routes := adminRouteAuthorities(t)

	var stale []string
	for _, m := range seedmenu.AdminMenus() {
		if _, ok := routes[m.Authority]; !ok {
			stale = append(stale, m.Authority+"\t("+m.Title+" "+m.Path+")")
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("tools/seed/seedmenu 里有 %d 个权限点对不上任何已注册的 /api/v1/admin/* 路由"+
			"（路由改名或删除后没同步清单，勾了也不生效）：\n%s",
			len(stale), strings.Join(stale, "\n"))
	}
}

// TestSeededAuthoritiesUnique authority 是 seed 的自然键，重复会让同一个权限点插两次
// （第二次被 SELECT 命中而复用，标题以先写入的为准 —— 症状是"改了标题不生效"）。
func TestSeededAuthoritiesUnique(t *testing.T) {
	seen := make(map[string]string)
	for _, m := range seedmenu.AdminMenus() {
		if prev, dup := seen[m.Authority]; dup {
			t.Errorf("权限点 %s 重复：%q 与 %q", m.Authority, prev, m.Title)
			continue
		}
		seen[m.Authority] = m.Title
	}
}
