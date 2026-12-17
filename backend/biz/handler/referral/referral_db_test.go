package referral

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

// 2.6.3.0 复查 smart-1（主人 Q78）：推广返佣关着的时候，客户的「我的推广」接口不给推广码
// （客户中心入口也藏起来），免得客户拿着推广链接以为能拿佣金。开着的时候照旧给。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。
func TestMy_NoReferralCodeWhenDisabled(t *testing.T) {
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
	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("refmy_%d", time.Now().UnixNano())).Scan(&userID); err != nil {
		t.Skipf("seed user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })

	call := func(enabled string) map[string]any {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO config (key, value, title, description, config_group, user_visible, type)
			VALUES ('referral.enabled', $1, '推广返佣', '推广返佣配置', 'referral', false, 'string')
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, enabled); err != nil {
			t.Fatal(err)
		}
		c := app.NewContext(1)
		c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(userID)})
		My(ctx, c)
		var body struct {
			Data map[string]any `json:"data"`
		}
		if err := sonic.Unmarshal(c.Response.Body(), &body); err != nil {
			t.Fatalf("应答不是 JSON: %s", c.Response.Body())
		}
		return body.Data
	}

	off := call("false")
	if code, _ := off["code"].(string); code != "" {
		t.Errorf("返佣关着时不该给推广码，得到 %q", code)
	}
	if off["enabled"] != false {
		t.Errorf("返佣关着时应答应带 enabled=false，得到 %v", off["enabled"])
	}
	on := call("true")
	if code, _ := on["code"].(string); code == "" {
		t.Errorf("返佣开着时应给推广码，应答 %v", on)
	}
	if on["enabled"] != true {
		t.Errorf("返佣开着时应答应带 enabled=true，得到 %v", on["enabled"])
	}
}
