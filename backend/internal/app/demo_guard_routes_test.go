package app

import (
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// TestDemoAllowlistMatchesRegisteredRoutes 保证演示站放行白名单里的每一条都对应一个真实注册的管理端路由，
// 且不含触碰 keepTables、外网支付/上游开通、代登录或审批通配的高危规则。
func TestDemoAllowlistMatchesRegisteredRoutes(t *testing.T) {
	prev := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prev })
	cfg := &config.Config{}
	cfg.Security.JWT.Secret = "demo-allowlist-test-secret-0123456789"
	cfg.Security.JWT.AdminSecret = "demo-allowlist-test-admin-secret-012345"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
	cfg.Module.Domain.Enabled, cfg.Module.Mail.Enabled = true, true
	cfg.Module.AccessKey.Enabled, cfg.Module.InstanceTransfer.Enabled, cfg.Module.Interop.Enabled = true, true, true
	globals.Cfg = cfg
	if err := middleware.InitJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	hlog.SetLevel(hlog.LevelError)
	h := server.New()
	for _, m := range BuiltinHTTPModules() {
		m.RegisterHTTP(h)
	}
	routesByMethod := map[string][]string{}
	for _, r := range h.Routes() {
		routesByMethod[r.Method] = append(routesByMethod[r.Method], r.Path)
	}

	// 严禁回流白名单的危险规则片段（keepTables、上游开通、网关查单、代登录、通配审批）
	forbiddenSubstrings := []string{
		"/products", "/pricing-plans", "/pricing-items", "/spec-templates", "/coupon-templates",
		"/impersonate", "/activate", "/payments/", "/pay-balance", "/orders/:id/adjust", "/orders/:id/cancel",
		"/approvals/:type", "/approvals/refund/:id/approve", "/approvals/offline_payment/:id/approve",
	}

	for _, rule := range middleware.DemoAllowedAdminWrites() {
		key := rule.Method + " " + rule.Pattern
		for _, bad := range forbiddenSubstrings {
			if strings.Contains(rule.Pattern, bad) {
				t.Errorf("演示站白名单禁止包含高危规则片段 %q: %s", bad, key)
			}
		}
		matched := false
		for _, regPath := range routesByMethod[rule.Method] {
			if regPath == rule.Pattern || middleware.MatchDemoRouteTemplate(rule.Pattern, regPath) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("演示站白名单里有未注册的路由（可能拼错或已删除）: %s", key)
		}
	}
}
