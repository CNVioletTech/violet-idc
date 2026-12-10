package order_service

// 下单实名检查（交付模块 B2）：只拦「所选可用区要求实名 + 客户未实名」，其余一律放行。
// 需要真实 PostgreSQL（APP_DATABASE_URL）且已迁移交付模块的表，否则跳过。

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

func TestZoneRealNameGate(t *testing.T) {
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
	var region, zoneOn, zoneInherit int64
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (code, name, type) VALUES ($1, '地域', 'region') RETURNING id`, "rg-"+sfx).Scan(&region); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (parent_id, code, name, type) VALUES ($1, $2, '强制实名区', 'zone') RETURNING id`, region, "zon-"+sfx).Scan(&zoneOn); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (parent_id, code, name, type) VALUES ($1, $2, '普通区', 'zone') RETURNING id`, region, "zin-"+sfx).Scan(&zoneInherit); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM resource_domains WHERE id IN ($1, $2, $3)`, region, zoneOn, zoneInherit)
	if _, err := pool.Exec(ctx, `INSERT INTO zone_settings (zone_id, realname_policy) VALUES ($1, 'on')`, zoneOn); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM zone_settings WHERE zone_id = $1`, zoneOn)

	unverified := &entity.Tenant{Id: 1, RealNameStatus: 0}
	reviewing := &entity.Tenant{Id: 2, RealNameStatus: 2}
	verified := &entity.Tenant{Id: 3, RealNameStatus: 1}

	wantBlock := code.ZoneRealNameRequired
	if !edition.DeliveryHas(edition.DeliveryRealNameGate) {
		wantBlock = code.Success // 社区版不拦
	}
	cases := []struct {
		name   string
		tenant *entity.Tenant
		zone   int64
		want   int
	}{
		{"强制实名区 + 未实名 → 拦", unverified, zoneOn, wantBlock},
		{"强制实名区 + 审核中 → 拦", reviewing, zoneOn, wantBlock},
		{"强制实名区 + 已实名 → 放", verified, zoneOn, code.Success},
		{"跟随全局（关）的区 + 未实名 → 放", unverified, zoneInherit, code.Success},
		{"没选可用区 → 放", unverified, 0, code.Success},
		{"地域行（没有设置）→ 跟随全局 → 放", unverified, region, code.Success},
	}
	for _, c := range cases {
		if got := zoneRealNameGate(ctx, c.tenant, 0, c.zone); got != c.want {
			t.Errorf("%s：得到 %d，想要 %d", c.name, got, c.want)
		}
	}

	// 代客下单：不拦，只给提示
	n := adminRealNameNotice(ctx, unverified, 0, zoneOn)
	if edition.DeliveryHas(edition.DeliveryRealNameGate) {
		if n == nil || n.Code != code.ZoneRealNameRequired || n.Message == "" {
			t.Fatalf("未实名客户在强制实名区代客下单应带提示: %+v", n)
		}
	} else if n != nil {
		t.Fatalf("社区版不应给实名提示: %+v", n)
	}
	if adminRealNameNotice(ctx, verified, 0, zoneOn) != nil || adminRealNameNotice(ctx, unverified, 0, zoneInherit) != nil {
		t.Fatal("已实名 / 普通区不应有提示")
	}
}
