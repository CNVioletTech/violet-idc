package app

import (
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// TestMailModuleRoutes 企业邮箱模块的路由能注册（与域名、购物车等无冲突、不 panic），
// 产品线里有 mail，访客接口按约定回包。走 hertz 的进程内请求，不占端口。
func TestMailModuleRoutes(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	prevCfg := globals.Cfg
	cfg := *prevCfg
	cfg.Security.JWT.Secret = "mail-route-test-secret"
	cfg.Security.JWT.AdminSecret = "mail-route-test-admin-secret"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
	globals.Cfg = &cfg
	t.Cleanup(func() { globals.Cfg = prevCfg })
	if err := middleware.InitJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	h := server.New()
	RegisterCommonRoutes(h)
	for _, m := range optionalHTTPModules() {
		m.RegisterHTTP(h)
	}
	want := map[string]bool{
		"GET /api/v1/mail/editions": false, "POST /api/v1/mail/cart": false, "PUT /api/v1/mail/mailboxes/:id/domain": false,
		"POST /api/v1/mail/mailboxes/:id/dns/apply": false, "POST /api/v1/mail/mailboxes/:id/add-users": false,
		"POST /api/v1/admin/mail/tasks/:id/retry": false, "POST /api/v1/admin/mail/editions/sync": false,
	}
	for _, r := range h.Routes() {
		if _, ok := want[r.Method+" "+r.Path]; ok {
			want[r.Method+" "+r.Path] = true
		}
	}
	for k, ok := range want {
		if !ok {
			t.Errorf("路由没注册: %s", k)
		}
	}

	w := ut.PerformRequest(h.Engine, consts.MethodGet, "/api/v1/product-lines", nil)
	if !strings.Contains(w.Body.String(), `"key":"mail"`) {
		t.Fatalf("产品线列表里应有 mail（不可用时 available=false）: %s", w.Body.String())
	}
	w = ut.PerformRequest(h.Engine, consts.MethodGet, "/api/v1/mail/editions", nil)
	var body struct {
		Code int `json:"code"`
		Data struct {
			List   []any `json:"list"`
			Notice struct {
				NoRefund bool   `json:"no_refund"`
				Text     string `json:"text"`
			} `json:"notice"`
		} `json:"data"`
	}
	if err := sonic.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != 10000 || !body.Data.Notice.NoRefund || body.Data.Notice.Text == "" {
		t.Fatalf("访客看版本列表与不退款提示: %s", w.Body.String())
	}
	w = ut.PerformRequest(h.Engine, consts.MethodGet, "/api/v1/mail/mailboxes", nil)
	if w.Code != 401 {
		t.Fatalf("未登录应 401，得到 %d %s", w.Code, w.Body.String())
	}
}
