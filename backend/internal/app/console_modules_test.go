package app

import (
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 全部模块（核心 + 可选：域名、商业版、控制台配套）一起注册不冲突；
// /api/v1/product-lines 只有一处；商业版与控制台配套的实体都进了迁移清单。
func TestConsoleAndCommercialModulesRegister(t *testing.T) {
	prev := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prev })
	cfg := &config.Config{}
	cfg.Security.JWT.Secret = "console-route-test-secret"
	cfg.Security.JWT.AdminSecret = "console-route-test-admin-secret"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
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
	count := map[string]int{}
	for _, r := range h.Routes() {
		count[r.Method+" "+r.Path]++
	}
	for _, k := range []string{
		"GET /api/v1/product-lines", "GET /api/v1/admin/product-lines", "GET /api/v1/search", "GET /api/v1/admin/search",
		"GET /api/v1/instance-activities", "POST /api/v1/ticket-attachments", "GET /api/v1/ticket-files/:token",
		"GET /api/v1/access-keys", "POST /api/open/v1/instances/:id/power", "POST /api/v1/instance-transfers/:id/accept",
		"GET /api/v1/admin/instance-transfers", "GET /api/v1/domain/availability",
	} {
		if count[k] != 1 {
			t.Errorf("%s 注册了 %d 次（应为 1）", k, count[k])
		}
	}
	want := map[string]bool{"api_key_policies": false, "instance_transfers": false, "product_line_settings": false,
		"ticket_attachments": false, "tenant_audit_logs": false, "domain_names": false}
	seen := map[string]int{}
	for _, e := range FullMigrationEntities() {
		if m, ok := e.(interface{ TableMeta() *migrate.TableMeta }); ok {
			name := m.TableMeta().Name
			seen[name]++
			if _, ok := want[name]; ok {
				want[name] = true
			}
		}
	}
	for k, ok := range want {
		if !ok {
			t.Errorf("迁移清单缺 %s", k)
		}
	}
	for k, n := range seen {
		if n > 1 {
			t.Errorf("迁移清单里 %s 出现了 %d 次", k, n)
		}
	}
	jobs := 0
	for _, m := range optionalModules {
		if m.jobs != nil {
			jobs++
		}
	}
	if jobs < 3 { // 域名、过户超时、附件清理
		t.Errorf("可选模块定时任务只有 %d 个", jobs)
	}
}
