package delivery_service

// 选购页可用区带 product_id 时实名要求叠加商品「实名要求」（2.6.0.0，商业版）。需要真实 PostgreSQL，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestStorefrontZonesProductRealName(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano()%1e9)
	var region, zoneOn, zoneIn int64
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (code, name, type) VALUES ($1, $1, 'region') RETURNING id`, "sfrg-"+sfx).Scan(&region); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (parent_id, code, name, type) VALUES ($1, $2, 'A', 'zone') RETURNING id`, region, "sfa-"+sfx).Scan(&zoneOn); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (parent_id, code, name, type) VALUES ($1, $2, 'B', 'zone') RETURNING id`, region, "sfb-"+sfx).Scan(&zoneIn); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UnixNano()%1e9 + 9_200_000_000
	pOn, pOff := base+1, base+2
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM product_compliance WHERE product_id IN ($1, $2)`, pOn, pOff)
		_, _ = pool.Exec(bg, `DELETE FROM zone_settings WHERE zone_id IN ($1, $2)`, zoneOn, zoneIn)
		_, _ = pool.Exec(bg, `DELETE FROM resource_domains WHERE id IN ($1, $2, $3)`, region, zoneOn, zoneIn)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO zone_settings (zone_id, realname_policy) VALUES ($1, 'on')`, zoneOn); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO product_compliance (product_id, realname_policy) VALUES ($1, 'on'), ($2, 'off')`, pOn, pOff); err != nil {
		t.Fatal(err)
	}
	req := func(pid int64) map[int64]bool {
		t.Helper()
		list, f := StorefrontZonesFor(ctx, region, pid, 0, false)
		if f != nil {
			t.Fatal(f)
		}
		out := map[int64]bool{}
		for _, z := range list {
			out[z.ID] = z.Requirements.RealName
		}
		return out
	}
	// 全站开关先关上（测试结束恢复原值）：不带商品时 A 要求、B 不要求
	var prev string
	had := pool.QueryRow(ctx, `SELECT config_value FROM site_configs WHERE config_key = 'compliance.realname_required'`).Scan(&prev) == nil
	if _, err := pool.Exec(ctx, `
		INSERT INTO site_configs (config_key, config_value, config_group) VALUES ('compliance.realname_required', 'false', 'features')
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
	if r := req(0); !r[zoneOn] || r[zoneIn] {
		t.Fatalf("不带商品：A 要求、B 不要求，得到 %+v", r)
	}
	if r := req(pOn); !r[zoneOn] || !r[zoneIn] {
		t.Fatalf("商品必须实名：两个区都要求，得到 %+v", r)
	}
	if r := req(pOff); r[zoneOn] || r[zoneIn] {
		t.Fatalf("商品不需要：两个区都不要求，得到 %+v", r)
	}
}
