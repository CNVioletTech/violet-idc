package app

import (
	"context"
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

// TestDomainModuleRoutes 域名模块与购物车非商品行的路由能注册（无冲突、不 panic），
// 访客接口按约定回包。走 hertz 的进程内请求，不占端口。
func TestDomainModuleRoutes(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	prevCfg := globals.Cfg
	cfg := *prevCfg
	cfg.Security.JWT.Secret = "domain-route-test-secret"
	cfg.Security.JWT.AdminSecret = "domain-route-test-admin-secret"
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
	RegisterCommonRoutes(h) // 含 /api/v1/cart/ext/*（与 /api/v1/cart/:id 同级）
	for _, m := range optionalHTTPModules() {
		m.RegisterHTTP(h)
	}
	want := map[string]bool{
		"GET /api/v1/product-lines": false, "POST /api/v1/domain/check": false, "GET /api/v1/domains/:id/records": false,
		"POST /api/v1/cart/ext": false, "PUT /api/v1/cart/ext/:id": false, "POST /api/v1/admin/domain/tasks/:id/retry": false,
		"POST /api/v1/admin/domain/registrars/:name/consent": false,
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
	var body struct {
		Code int `json:"code"`
		Data struct {
			List []struct {
				Key string `json:"key"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := sonic.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != 10000 {
		t.Fatalf("product-lines: %s", w.Body.String())
	}
	found := false
	for _, l := range body.Data.List {
		found = found || l.Key == "domain"
	}
	if !found {
		t.Fatalf("产品线列表里应有 domain: %s", w.Body.String())
	}
	// 未登录访问客户端接口：401
	w = ut.PerformRequest(h.Engine, consts.MethodGet, "/api/v1/domains", nil)
	if w.Code != 401 {
		t.Fatalf("未登录应 401，得到 %d %s", w.Code, w.Body.String())
	}
	// 访客查询不带验证码：72005（产品线不可用时是 72001）
	w = ut.PerformRequest(h.Engine, consts.MethodPost, "/api/v1/domain/check",
		&ut.Body{Body: strings.NewReader(`{"names":["example.com"]}`), Len: -1}, ut.Header{Key: "Content-Type", Value: "application/json"})
	if !strings.Contains(w.Body.String(), `"code":72005`) && !strings.Contains(w.Body.String(), `"code":72001`) {
		t.Fatalf("访客查询: %s", w.Body.String())
	}
	_ = context.Background()
}
