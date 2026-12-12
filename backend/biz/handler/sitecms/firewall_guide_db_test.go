package sitecms

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
)

// 2.6.1 #110 A13：出厂补齐后，客户端从 /api/v1/site/bootstrap 的 site 里能读到教程链接这一格（默认空）。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。
func TestFirewallGuideURLInBootstrap(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var had bool
	var old string
	had = pool.QueryRow(ctx, `SELECT config_value FROM site_configs WHERE config_key = 'console.firewall_guide_url'`).Scan(&old) == nil
	t.Cleanup(func() {
		if had {
			_, _ = pool.Exec(context.Background(), `UPDATE site_configs SET config_value = $1 WHERE config_key = 'console.firewall_guide_url'`, old)
		} else {
			_, _ = pool.Exec(context.Background(), `DELETE FROM site_configs WHERE config_key = 'console.firewall_guide_url'`)
		}
	})
	EnsureConfigDefaults(ctx, pool)
	site := fetchConfigs(ctx)
	v, ok := site["console.firewall_guide_url"]
	if !ok {
		t.Fatal("bootstrap 的 site 里应有 console.firewall_guide_url")
	}
	if !had && v != "" {
		t.Fatalf("出厂值应为空串，得到 %q", v)
	}
	var group, label string
	_ = pool.QueryRow(ctx, `SELECT config_group, label FROM site_configs WHERE config_key = 'console.firewall_guide_url'`).Scan(&group, &label)
	if group != "console" || label != "安全组 / 防火墙配置教程链接" {
		t.Fatalf("分组 / 标签不对: %q %q", group, label)
	}
}
