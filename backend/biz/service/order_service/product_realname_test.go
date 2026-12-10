package order_service

// 商品「实名要求」（2.6.0.0）：商品设了必须 / 不需要听商品 → 商品跟随看可用区 → 可用区也跟随看全站开关。
// 代客下单不拦只提示。社区版一律不拦、不提示。需要真实 PostgreSQL 且已迁移，否则跳过。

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

func TestProductRealNameGate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var one int
	if err := pool.QueryRow(ctx, `SELECT 1 FROM product_compliance LIMIT 1`).Scan(&one); err != nil && err.Error() != "no rows in result set" {
		t.Skipf("skip: product_compliance 还没迁移: %v", err)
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
	region := mk(nil, "prg-"+sfx, "region")
	zoneOn := mk(region, "pzon-"+sfx, "zone")
	zoneOff := mk(region, "pzoff-"+sfx, "zone")
	zoneInherit := mk(region, "pzin-"+sfx, "zone")
	// 商品实名要求只看 product_compliance（不查 products），用不会撞上真实商品的大号
	base := time.Now().UnixNano()%1e9 + 9_000_000_000
	pOn, pOff, pInherit, pNone := base+1, base+2, base+3, base+4
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM product_compliance WHERE product_id IN ($1, $2, $3)`, pOn, pOff, pInherit)
		_, _ = pool.Exec(bg, `DELETE FROM zone_settings WHERE zone_id IN ($1, $2)`, zoneOn, zoneOff)
		_, _ = pool.Exec(bg, `DELETE FROM resource_domains WHERE id IN ($1, $2, $3, $4)`, region, zoneOn, zoneOff, zoneInherit)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO zone_settings (zone_id, realname_policy) VALUES ($1, 'on'), ($2, 'off')`, zoneOn, zoneOff); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO product_compliance (product_id, realname_policy) VALUES ($1, 'on'), ($2, 'off'), ($3, 'inherit')`,
		pOn, pOff, pInherit); err != nil {
		t.Fatal(err)
	}
	unverified := &entity.Tenant{Id: 1, RealNameStatus: 0}
	reviewing := &entity.Tenant{Id: 2, RealNameStatus: 2}
	verified := &entity.Tenant{Id: 3, RealNameStatus: 1}
	pro := edition.DeliveryHas(edition.DeliveryRealNameGate)
	want := func(c int) int {
		if !pro {
			return code.Success // 社区版不拦
		}
		return c
	}
	type tc struct {
		name    string
		tenant  *entity.Tenant
		product int64
		zone    int64
		want    int
	}
	run := func(cases []tc) {
		t.Helper()
		for _, c := range cases {
			if got := zoneRealNameGate(ctx, c.tenant, c.product, c.zone); got != c.want {
				t.Errorf("%s：得到 %d，想要 %d", c.name, got, c.want)
			}
		}
	}

	setSiteRealName(t, false)
	run([]tc{
		{"全站关 + 商品必须 + 没选可用区 + 未实名 → 拦（72934）", unverified, pOn, 0, want(code.ProductRealNameRequired)},
		{"全站关 + 商品必须 + 区单独关 + 未实名 → 拦（72934，商品优先）", unverified, pOn, zoneOff, want(code.ProductRealNameRequired)},
		{"全站关 + 商品必须 + 审核中 → 拦", reviewing, pOn, zoneInherit, want(code.ProductRealNameRequired)},
		{"全站关 + 商品必须 + 已实名 → 放", verified, pOn, 0, code.Success},
		{"商品不需要 + 区单独开 + 未实名 → 放（商品优先）", unverified, pOff, zoneOn, code.Success},
		{"商品跟随 + 区单独开 + 未实名 → 拦（72920）", unverified, pInherit, zoneOn, want(code.ZoneRealNameRequired)},
		{"没设置的商品 = 跟随 + 区单独开 → 拦（72920）", unverified, pNone, zoneOn, want(code.ZoneRealNameRequired)},
		{"商品跟随 + 跟随全局的区 + 全站关 → 放", unverified, pInherit, zoneInherit, code.Success},
		{"商品跟随 + 没选可用区 + 全站关 → 放", unverified, pInherit, 0, code.Success},
	})

	setSiteRealName(t, true)
	run([]tc{
		{"全站开 + 商品不需要 + 没选可用区 → 放", unverified, pOff, 0, code.Success},
		{"全站开 + 商品不需要 + 跟随全局的区 → 放", unverified, pOff, zoneInherit, code.Success},
		{"全站开 + 商品跟随 + 没选可用区 → 拦（72933）", unverified, pInherit, 0, want(code.SiteRealNameRequired)},
		{"全站开 + 商品跟随 + 区单独关 → 放", unverified, pInherit, zoneOff, code.Success},
		{"全站开 + 商品跟随 + 跟随全局的区 → 拦（72920）", unverified, pInherit, zoneInherit, want(code.ZoneRealNameRequired)},
	})

	// 代客下单：不拦，只提示；商品要求的提示码是 72934
	n := adminRealNameNotice(ctx, unverified, pOn, zoneOff)
	if pro {
		if n == nil || n.Code != code.ProductRealNameRequired || n.Message == "" {
			t.Errorf("商品必须实名时代客下单应提示 72934: %+v", n)
		}
	} else if n != nil {
		t.Errorf("社区版不应提示: %+v", n)
	}
	if n := adminRealNameNotice(ctx, unverified, pOff, zoneOn); n != nil {
		t.Errorf("商品不需要实名时代客下单不该提示: %+v", n)
	}
	if n := adminRealNameNotice(ctx, verified, pOn, 0); n != nil {
		t.Errorf("已实名不该提示: %+v", n)
	}
}
