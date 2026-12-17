package sitecms

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
)

// 2.6.3.0 复查 smart-1（主人 Q78）：客户中心「推广返佣」入口跟着 referral.enabled 走。
// 这个开关在 config 表（后台「返佣配置」），不在站点信息里，客户端从 /api/v1/site/bootstrap 的
// site["features.referral"] 读（和发票、代理商中心这些功能开关同一个口径）。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。
func TestBootstrapCarriesReferralFeature(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var old string
	had := pool.QueryRow(ctx, `SELECT value FROM config WHERE key = 'referral.enabled'`).Scan(&old) == nil
	t.Cleanup(func() {
		if had {
			_, _ = pool.Exec(context.Background(), `UPDATE config SET value = $1 WHERE key = 'referral.enabled'`, old)
		} else {
			_, _ = pool.Exec(context.Background(), `DELETE FROM config WHERE key = 'referral.enabled'`)
		}
	})
	set := func(v string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO config (key, value, title, description, config_group, user_visible, type)
			VALUES ('referral.enabled', $1, '推广返佣', '推广返佣配置', 'referral', false, 'string')
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ val, want string }{{"false", "false"}, {"true", "true"}} {
		set(tc.val)
		site, _ := buildBootstrap(ctx)["site"].(map[string]string)
		if got, ok := site["features.referral"]; !ok || got != tc.want {
			t.Errorf("referral.enabled=%s 时 bootstrap 的 site[features.referral] 应为 %q，得到 %q（有这一项=%v）", tc.val, tc.want, got, ok)
		}
	}
}
