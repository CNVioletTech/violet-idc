package delivery_service

// 交付模块集成测试的公共夹具（两个版本都编译）：真实 PostgreSQL（APP_DATABASE_URL），连不上就跳过；
// 模拟的 PVE 服务端。需要商业插件（魔方云）的用例在 delivery_integration_test.go（!community）。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	_ "Printf/backend_template/plugins/provisioner"

	"github.com/bytedance/sonic"
)

func fakePVESrv(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("对上游只允许只读调用，收到 %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!smart=sec" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api2/json/version":
			_, _ = w.Write([]byte(`{"data":{"version":"8.2.4"}}`))
		case "/api2/json/nodes":
			_, _ = w.Write([]byte(`{"data":[{"node":"pve1"},{"node":"pve2"}]}`))
		case "/api2/json/cluster/resources":
			_, _ = w.Write([]byte(`{"data":[{"vmid":9000,"name":"rocky-9-tpl","template":1},{"vmid":9001,"name":"win2019-tpl","template":1}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

type fixture struct {
	t     *testing.T
	ctx   context.Context
	sfx   string
	clean []string
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := globals.DB.Pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fixture) id(sql string, args ...any) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (f *fixture) endpoint(plugin, title string, cfg map[string]string) int64 {
	raw, _ := sonic.Marshal(cfg)
	id := f.id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, $3::jsonb, true) RETURNING id`,
		plugin, title+f.sfx, string(raw))
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM provisioner_endpoints WHERE id = %d`, id),
		fmt.Sprintf(`DELETE FROM provisioner_endpoint_health WHERE endpoint_id = %d`, id),
		fmt.Sprintf(`DELETE FROM os_image_zones WHERE image_id IN (SELECT id FROM os_images WHERE endpoint_id = %d)`, id),
		fmt.Sprintf(`DELETE FROM os_images WHERE endpoint_id = %d`, id))
	return id
}

func setup(t *testing.T) *fixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	var one int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM zone_settings LIMIT 1`).Scan(&one); err != nil && !strings.Contains(err.Error(), "no rows") {
		t.Skipf("skip: 交付模块的表还没迁移: %v", err)
	}
	f := &fixture{t: t, ctx: ctx, sfx: fmt.Sprintf("-%d", time.Now().UnixNano()%1e9)}
	t.Cleanup(func() {
		for i := len(f.clean) - 1; i >= 0; i-- {
			_, _ = globals.DB.Pool.Exec(ctx, f.clean[i])
		}
	})
	return f
}

func ptr(s string) *string { return &s }
func iptr(n int) *int      { return &n }
