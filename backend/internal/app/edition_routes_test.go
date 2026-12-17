package app

import (
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

// 只有一个版本：原来「商业版才有」的接口现在都在开源核心里（带不带 paidplugins 标签都一样），
// 经典版控制台的切换接口没了；/api/v1/site/version 报 oss、功能键全部 true（接口约定 1.4）。
func TestEditionRoutes(t *testing.T) {
	prev := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prev })
	cfg := &config.Config{}
	cfg.Security.JWT.Secret = "edition-route-test-secret-0123456789"
	cfg.Security.JWT.AdminSecret = "edition-route-test-admin-secret-0123456789"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
	cfg.Module.Domain.Enabled, cfg.Module.Mail.Enabled = true, true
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
	have := map[string]bool{}
	for _, r := range h.Routes() {
		have[r.Method+" "+r.Path] = true
	}
	shared := []string{
		"GET /api/v1/site/version", "GET /api/v1/product-lines", "POST /api/v1/cart/checkout",
		"GET /api/v1/admin/icp-filings", "GET /api/v1/admin/promotions", "GET /api/v1/admin/license/status",
		"GET /api/v1/admin/update/check", "POST /pvecloud/webhook",
		// 2.6.0.0 实名：后台手工设置实名状态与变更记录两版都有
		"POST /api/v1/admin/tenants/:id/real-name-status", "GET /api/v1/admin/tenants/:id/real-name-status/logs",
	}
	// 2.6.2.0 及以前只有商业版才注册的接口
	formerlyCommercial := []string{
		"GET /api/v1/domain/availability", "GET /api/v1/mail/editions",
		"GET /api/v1/access-keys", "GET /api/v1/instance-transfers/outgoing", "GET /api/v1/admin/resellers",
		"GET /api/open/v1/products", "GET /api/v1/admin/channel-codes", "GET /api/v1/admin/membership-levels",
		"GET /api/v1/referral/my", "GET /api/v1/admin/real-name/pending", "GET /api/v1/admin/fapiao-requests",
		"GET /api/v1/contracts", "GET /api/v1/admin/risk/blacklists", "GET /api/v1/admin/reports/summary",
		"GET /api/v1/admin/insight/advices", "GET /api/v1/admin/health/scores", "GET /api/v1/admin/migration/jobs",
		"POST /api/v1/admin/products/import-upstream", "POST /api/v1/admin/products/upstream-batch/preview",
		"GET /api/v1/admin/products/upstream-batch/jobs/:id",
		// 2.6.0.0 实名：商品「实名要求」、实名认证「全部记录」只商业版
		"GET /api/v1/admin/products/:id/realname-policy", "PUT /api/v1/admin/products/:id/realname-policy",
		"GET /api/v1/admin/real-name/records",
	}
	for _, k := range append(shared, formerlyCommercial...) {
		if !have[k] {
			t.Errorf("应该有 %s（全部功能都在开源核心里）", k)
		}
	}
	for k := range have {
		if strings.Contains(k, "/console-ui") {
			t.Errorf("经典版控制台已拿掉，不该再有切换接口 %s", k)
		}
	}
	zjmf := false
	for k := range have {
		if strings.Contains(k, " /zjmf/") {
			zjmf = true
		}
	}
	if !zjmf {
		t.Error("魔方 V10 兼容层（/zjmf/*）应该有")
	}

	w := ut.PerformRequest(h.Engine, "GET", "/api/v1/site/version", nil)
	body := string(w.Body.Bytes())
	for _, want := range []string{`"edition":"oss"`, `"edition_label":""`, `"features"`, `"domain":true`, `"mail":true`,
		`"realname":true`, `"upstream":true`, `"classic_console":false`, `"paid_plugins":` + map[bool]string{true: "true", false: "false"}[edition.PaidPlugins()]} {
		if !strings.Contains(body, want) {
			t.Errorf("/api/v1/site/version 应包含 %s: %s", want, body)
		}
	}
	for _, bad := range []string{`"console":`, `社区版`, `商业版`, `smart-pro-`, `smart-community-`} {
		if strings.Contains(body, bad) {
			t.Errorf("/api/v1/site/version 不该再有 %s: %s", bad, body)
		}
	}
	// 运行期关掉的模块如实报 false（和前端约好的五个键，接口约定 10.5）：前端只对这五个键「明说 false 才藏」
	modules := []struct {
		key string
		sw  *config.ModuleSwitch
	}{
		{"domain", &cfg.Module.Domain}, {"mail", &cfg.Module.Mail}, {"access_key", &cfg.Module.AccessKey},
		{"instance_transfer", &cfg.Module.InstanceTransfer}, {"migration", &cfg.Module.Interop},
	}
	for _, m := range modules {
		m.sw.Enabled = true
	}
	w = ut.PerformRequest(h.Engine, "GET", "/api/v1/site/version", nil)
	for _, m := range modules {
		if body = string(w.Body.Bytes()); !strings.Contains(body, `"`+m.key+`":true`) {
			t.Errorf("模块开着时 features.%s 应为 true: %s", m.key, body)
		}
	}
	for _, m := range modules {
		m.sw.Enabled = false
		w = ut.PerformRequest(h.Engine, "GET", "/api/v1/site/version", nil)
		body = string(w.Body.Bytes())
		if !strings.Contains(body, `"`+m.key+`":false`) {
			t.Errorf("APP_MODULE 关掉 %s 时 features.%s 应为 false: %s", m.key, m.key, body)
		}
		// 别的键不受影响（老键恒 true）
		if !strings.Contains(body, `"realname":true`) {
			t.Errorf("关掉 %s 不该影响别的键: %s", m.key, body)
		}
		m.sw.Enabled = true
	}
}
