package order_service

// 全站「下单必须实名」打开时（复查 S5）：客户自助下单不管带不带可用区都拦——没选可用区回 72933；
// 可用区单独设成「关」的，选了它的订单不拦；单独设成「开」的照样拦。社区版一律不拦。
// 需要真实 PostgreSQL 且已迁移交付模块的表，否则跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
)

// setSiteRealName 设全站「下单必须实名」开关，测试结束恢复原值。
func setSiteRealName(t *testing.T, on bool) {
	t.Helper()
	ctx := context.Background()
	pool := globals.DB.Pool
	var prev string
	had := pool.QueryRow(ctx, `SELECT config_value FROM site_configs WHERE config_key = 'compliance.realname_required'`).Scan(&prev) == nil
	v := "false"
	if on {
		v = "true"
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO site_configs (config_key, config_value, config_group) VALUES ('compliance.realname_required', $1, 'features')
		ON CONFLICT (config_key) DO UPDATE SET config_value = EXCLUDED.config_value`, v); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			_, _ = pool.Exec(context.Background(), `UPDATE site_configs SET config_value = $1 WHERE config_key = 'compliance.realname_required'`, prev)
		} else {
			_, _ = pool.Exec(context.Background(), `DELETE FROM site_configs WHERE config_key = 'compliance.realname_required'`)
		}
	})
}

func TestSiteRealNameGate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var one int
	if err := pool.QueryRow(ctx, `SELECT 1 FROM zone_settings LIMIT 1`).Scan(&one); err != nil && err.Error() != "no rows in result set" {
		t.Skipf("skip: 交付模块的表还没迁移: %v", err)
	}
	sfx := fmt.Sprintf("%d", time.Now().UnixNano()%1e9)
	mk := func(parent any, codeStr, typ string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (parent_id, code, name, type) VALUES ($1, $2, $2, $3) RETURNING id`,
			parent, codeStr, typ).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	region := mk(nil, "srg-"+sfx, "region")
	zoneOff := mk(region, "szoff-"+sfx, "zone")
	zoneOn := mk(region, "szon-"+sfx, "zone")
	zoneInherit := mk(region, "szin-"+sfx, "zone")
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM zone_settings WHERE zone_id IN ($1, $2)`, zoneOff, zoneOn)
		_, _ = pool.Exec(context.Background(), `DELETE FROM resource_domains WHERE id IN ($1, $2, $3, $4)`, region, zoneOff, zoneOn, zoneInherit)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO zone_settings (zone_id, realname_policy) VALUES ($1, 'off'), ($2, 'on')`, zoneOff, zoneOn); err != nil {
		t.Fatal(err)
	}
	unverified := &entity.Tenant{Id: 1, RealNameStatus: 0}
	verified := &entity.Tenant{Id: 3, RealNameStatus: 1}
	pro := edition.DeliveryHas(edition.DeliveryRealNameGate)
	want := func(c int) int {
		if !pro {
			return code.Success // 社区版不拦
		}
		return c
	}

	// 全站打开
	setSiteRealName(t, true)
	cases := []struct {
		name   string
		tenant *entity.Tenant
		zone   int64
		want   int
	}{
		{"全站开 + 没选可用区 + 未实名 → 拦（72933）", unverified, 0, want(code.SiteRealNameRequired)},
		{"全站开 + 跟随全局的区 + 未实名 → 拦（72920）", unverified, zoneInherit, want(code.ZoneRealNameRequired)},
		{"全站开 + 区单独设成关 + 未实名 → 放", unverified, zoneOff, code.Success},
		{"全站开 + 区单独设成开 + 未实名 → 拦（72920）", unverified, zoneOn, want(code.ZoneRealNameRequired)},
		{"全站开 + 没选可用区 + 已实名 → 放", verified, 0, code.Success},
	}
	for _, c := range cases {
		if got := zoneRealNameGate(ctx, c.tenant, 0, c.zone); got != c.want {
			t.Errorf("%s：得到 %d，想要 %d", c.name, got, c.want)
		}
	}
	// 代客下单不拦，只提示
	if n := adminRealNameNotice(ctx, unverified, 0, 0); pro && (n == nil || n.Code != code.SiteRealNameRequired) {
		t.Errorf("全站开时代客下单（没选可用区）应提示 72933: %+v", n)
	} else if !pro && n != nil {
		t.Errorf("社区版不应提示: %+v", n)
	}

	// 全站关：只有单独设成「开」的区拦（不选它就绕过去了，第三步之前的已知口子，见对接说明）
	setSiteRealName(t, false)
	if got := zoneRealNameGate(ctx, unverified, 0, 0); got != code.Success {
		t.Errorf("全站关 + 没选可用区 → 放，得到 %d", got)
	}
	if got := zoneRealNameGate(ctx, unverified, 0, zoneOn); got != want(code.ZoneRealNameRequired) {
		t.Errorf("全站关 + 区单独设成开 → 拦，得到 %d", got)
	}
}
