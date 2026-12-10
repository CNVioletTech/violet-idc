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

// 两种构建注册的路由：商业版独有的接口在社区版里一条都不能有，社区版也有的接口两边都在；
// /api/v1/site/version 告诉前端当前是哪个构建（docs/editions.md「前端约定」）。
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
	commercial := []string{
		"GET /api/v1/admin/console-ui", "GET /api/v1/domain/availability", "GET /api/v1/mail/editions",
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
	for _, k := range shared {
		if !have[k] {
			t.Errorf("两种构建都该有 %s", k)
		}
	}
	for _, k := range commercial {
		if have[k] == edition.IsCommunity() {
			t.Errorf("%s：商业版该有、社区版不该有（当前构建 %s，注册了=%v）", k, edition.Name(), have[k])
		}
	}
	zjmf := false
	for k := range have {
		if strings.Contains(k, " /zjmf/") {
			zjmf = true
		}
	}
	if zjmf == edition.IsCommunity() {
		t.Errorf("魔方 V10 兼容层（/zjmf/*）：商业版该有、社区版不该有（注册了=%v）", zjmf)
	}

	w := ut.PerformRequest(h.Engine, "GET", "/api/v1/site/version", nil)
	body := string(w.Body.Bytes())
	if !strings.Contains(body, `"edition":"`+edition.Name()+`"`) || !strings.Contains(body, `"features"`) {
		t.Fatalf("/api/v1/site/version 没带构建信息: %s", body)
	}
	if edition.IsCommunity() && !strings.Contains(body, `"domain":false`) {
		t.Fatalf("社区版的 features.domain 应为 false: %s", body)
	}
}
