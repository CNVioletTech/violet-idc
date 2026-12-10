package cart_service

// 购物车结算按商品「实名要求」拦（2.6.0.0）：没带可用区的车行看「商品 → 全站」，带了可用区的看「商品 → 可用区」。
// 社区版一律不拦。需要真实 PostgreSQL，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
)

func TestCartProductRealNameGate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	var uid, tid int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "cprn-"+sfx).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, real_name_status) VALUES ($1, $2, 0) RETURNING id`, uid, "cprn").Scan(&tid); err != nil {
		t.Fatal(err)
	}
	var region, zoneOn int64
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (code, name, type) VALUES ($1, $1, 'region') RETURNING id`, "cprg-"+sfx).Scan(&region); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (parent_id, code, name, type) VALUES ($1, $2, $2, 'zone') RETURNING id`, region, "cpzon-"+sfx).Scan(&zoneOn); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UnixNano()%1e9 + 9_100_000_000
	pOn, pOff, pInherit := base+1, base+2, base+3
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM product_compliance WHERE product_id IN ($1, $2, $3)`, pOn, pOff, pInherit)
		_, _ = pool.Exec(bg, `DELETE FROM zone_settings WHERE zone_id = $1`, zoneOn)
		_, _ = pool.Exec(bg, `DELETE FROM resource_domains WHERE id IN ($1, $2)`, region, zoneOn)
		_, _ = pool.Exec(bg, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, uid)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO zone_settings (zone_id, realname_policy) VALUES ($1, 'on')`, zoneOn); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO product_compliance (product_id, realname_policy) VALUES ($1, 'on'), ($2, 'off'), ($3, 'inherit')`,
		pOn, pOff, pInherit); err != nil {
		t.Fatal(err)
	}
	var prev string
	had := pool.QueryRow(ctx, `SELECT config_value FROM site_configs WHERE config_key = 'compliance.realname_required'`).Scan(&prev) == nil
	setSite := func(v string) {
		if _, err := pool.Exec(ctx, `
			INSERT INTO site_configs (config_key, config_value, config_group) VALUES ('compliance.realname_required', $1, 'features')
			ON CONFLICT (config_key) DO UPDATE SET config_value = EXCLUDED.config_value`, v); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if had {
			_, _ = pool.Exec(context.Background(), `UPDATE site_configs SET config_value = $1 WHERE config_key = 'compliance.realname_required'`, prev)
		} else {
			_, _ = pool.Exec(context.Background(), `DELETE FROM site_configs WHERE config_key = 'compliance.realname_required'`)
		}
	})
	pro := edition.DeliveryHas(edition.DeliveryRealNameGate)
	want := func(c int) int {
		if !pro {
			return code.CartSuccess
		}
		return c
	}

	setSite("false")
	if got := cartRealNameGate(ctx, tid, []int64{pInherit, pOn}); got != want(code.ProductRealNameRequired) {
		t.Errorf("全站关 + 车里有必须实名的商品：得到 %d", got)
	}
	if got := cartRealNameGate(ctx, tid, []int64{pInherit, pOff}); got != code.CartSuccess {
		t.Errorf("全站关 + 没有必须实名的商品：得到 %d", got)
	}
	setSite("true")
	if got := cartRealNameGate(ctx, tid, []int64{pOff}); got != code.CartSuccess {
		t.Errorf("全站开 + 只有不需要实名的商品：得到 %d", got)
	}
	if got := cartRealNameGate(ctx, tid, []int64{pOff, pInherit}); got != want(code.SiteRealNameRequired) {
		t.Errorf("全站开 + 有跟随的商品：得到 %d", got)
	}
	if got := cartRealNameGate(ctx, tid, []int64{pInherit, pOn}); got != want(code.ProductRealNameRequired) {
		t.Errorf("全站开 + 有必须实名的商品：商品优先回 72934，得到 %d", got)
	}
	// 带了可用区的车行
	if got := cartZoneRealNameGate(ctx, tid, pOff, zoneOn); got != code.CartSuccess {
		t.Errorf("商品不需要 + 区要求：得到 %d", got)
	}
	if got := cartZoneRealNameGate(ctx, tid, pInherit, zoneOn); got != want(code.ZoneRealNameRequired) {
		t.Errorf("商品跟随 + 区要求：得到 %d", got)
	}
	if got := cartZoneRealNameGate(ctx, tid, pOn, zoneOn); got != want(code.ProductRealNameRequired) {
		t.Errorf("商品必须 + 区要求：得到 %d", got)
	}
}

// 车行只记了线路（没记可用区）、结算前商品的线路被全部取消：这一行结算时落不到可用区上，
// 也不在「没带可用区」那一批里——以前两道实名检查都不看它。商品设了「必须实名」要照样拦（社区版不拦）。
func TestCartRouteOnlyLineStillGated(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("cprnroute")
	f.Exec(`UPDATE tenants SET real_name_status = 0 WHERE id = $1`, tid)
	c := f.Req(uid, tid)
	zone := f.Zone(f.Region("华南"), "深圳一区", 0)
	r1 := f.Route(zone, "BGP", nil)
	p := f.Product("manual", nil, "10.00")
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{r1}}); fl != nil {
		t.Fatal(fl)
	}
	s := Get()
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1, RouteId: i64(r1)}); rc != code.CartSuccess {
		t.Fatalf("加购失败 %d", rc)
	}
	// 模拟只记了 _route_id 的车行（旧版本 / 回滚期间加购的）
	f.Exec(`UPDATE cart_items SET specs = specs - '_domain_id' WHERE tenant_id = $1`, tid)
	if _, fl := route_service.SaveProductScope(f.Ctx, p, route_service.SaveScopeInput{RouteIDs: []int64{}}); fl != nil {
		t.Fatal(fl)
	}
	f.Exec(`INSERT INTO product_compliance (product_id, realname_policy) VALUES ($1, 'on')`, p)
	f.Later(fmt.Sprintf(`DELETE FROM product_compliance WHERE product_id = %d`, p))

	want := code.ProductRealNameRequired
	if !edition.DeliveryHas(edition.DeliveryRealNameGate) {
		want = code.CartSuccess
	}
	if _, rc := s.Checkout(f.Ctx, c, &CheckoutReq{}); rc != want {
		t.Fatalf("只记线路的车行、商品必须实名、客户未实名：得到 %d，想要 %d", rc, want)
	}
}
