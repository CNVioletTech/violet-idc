package cart_service

// 全站「下单必须实名」打开时购物车结算也拦（复查 S5）：车里有商品行、客户未实名 → 72933；
// 只有域名 / 邮箱这类非商品行不拦；已实名不拦；社区版不拦。需要真实 PostgreSQL，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
)

func TestCartSiteRealNameGate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	tenant := func(name string, status int16) int64 {
		var uid, tid int64
		if err := pool.QueryRow(ctx, `INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, name+sfx).Scan(&uid); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, real_name_status) VALUES ($1, $2, $3) RETURNING id`, uid, name, status).Scan(&tid); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM tenants WHERE id = $1`, tid)
			_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, uid)
		})
		return tid
	}
	unverified := tenant("crn-a-", 0)
	verified := tenant("crn-b-", 1)
	var prev string
	had := pool.QueryRow(ctx, `SELECT config_value FROM site_configs WHERE config_key = 'compliance.realname_required'`).Scan(&prev) == nil
	if _, err := pool.Exec(ctx, `
		INSERT INTO site_configs (config_key, config_value, config_group) VALUES ('compliance.realname_required', 'true', 'features')
		ON CONFLICT (config_key) DO UPDATE SET config_value = EXCLUDED.config_value`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			_, _ = pool.Exec(context.Background(), `UPDATE site_configs SET config_value = $1 WHERE config_key = 'compliance.realname_required'`, prev)
		} else {
			_, _ = pool.Exec(context.Background(), `DELETE FROM site_configs WHERE config_key = 'compliance.realname_required'`)
		}
	})

	block := code.SiteRealNameRequired
	if !edition.DeliveryHas(edition.DeliveryRealNameGate) {
		block = code.CartSuccess
	}
	if got := cartRealNameGate(ctx, unverified, []int64{0, 0}); got != block {
		t.Errorf("全站开 + 车里有商品 + 未实名：得到 %d，想要 %d", got, block)
	}
	if got := cartRealNameGate(ctx, unverified, nil); got != code.CartSuccess {
		t.Errorf("只有非商品行不拦：得到 %d", got)
	}
	if got := cartRealNameGate(ctx, verified, []int64{0, 0}); got != code.CartSuccess {
		t.Errorf("已实名不拦：得到 %d", got)
	}
}
