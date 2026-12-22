package billing_engine

// 改线路保留天数、关「续费」开关时返回的影响面（复查建议修第 4 条）：只加提示，终止逻辑不变。
// 这里把「接口说下一轮出账会终止 / 转过期 N 台」和出账引擎真跑一轮的结果对上。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

func TestRouteChangeImpactMatchesEngine(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("impact")
	var prev *string
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT value FROM config WHERE key = 'billing.retain_days'`).Scan(&prev)
	f.Exec(`INSERT INTO config (key, value, description, title, user_visible, type) VALUES ('billing.retain_days', '7', '线路测试', '线路测试', false, 'number') ON CONFLICT (key) DO UPDATE SET value = '7'`)
	if prev != nil {
		f.Later(`UPDATE config SET value = '` + *prev + `' WHERE key = 'billing.retain_days'`)
	} else {
		f.Later(`DELETE FROM config WHERE key = 'billing.retain_days'`)
	}
	zone := f.Zone(f.Region("西南"), "成都二区", 0)
	r := f.Route(zone, "影响面", nil)
	other := f.Route(zone, "别的线路", nil)
	p := f.Product("manual", nil, "10.00")
	mk := func(route int64, status int, billing, expires, suspended string, autoRenew bool) int64 {
		id := f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price,
			purchased_at, expires_at, suspended_at, billing_status, auto_renew)
			VALUES ($1, $2, '影响面测试', '{}'::jsonb, $3, 'prepaid', 'monthly', 10, NOW() - interval '60 days',
			        NOW() - $4::interval, NOW() - NULLIF($5, '')::interval, $6, $7) RETURNING id`,
			tid, p, status, expires, suspended, billing, autoRenew)
		if route > 0 {
			f.Exec(`INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id) VALUES ($1, $2, $3)`, id, route, zone)
		}
		return id
	}
	exp2 := mk(r, 3, "normal", "2 days", "", false)              // 过期 2 天
	exp5 := mk(r, 3, "normal", "5 days", "", false)              // 过期 5 天
	ov2 := mk(r, 2, "overdue", "-20 days", "2 days", false)      // 欠费暂停 2 天
	adminSusp := mk(r, 2, "normal", "-20 days", "9 days", false) // 管理员手动暂停：不属于欠费终止
	running := mk(r, 1, "normal", "-20 days", "", true)          // 运行中、开着自动续费、没到期
	due := mk(r, 1, "normal", "1 minute", "", true)              // 开着自动续费、已到期
	otherExp := mk(other, 3, "normal", "5 days", "", false)      // 别的线路上的：不算
	// 管理员暂停 9 天、又欠了费（2.6.3.1 R3-4）：保留期从标欠费那一刻加宽限期算，不按暂停时间
	adminOv := func(overdueDays int) int64 {
		id := mk(r, 2, "overdue", "-20 days", "9 days", false)
		f.Exec(`UPDATE service_instances SET extra = jsonb_build_object('suspension', '{"code": "admin"}'::jsonb,
		        'overdue_since', to_jsonb(NOW() - make_interval(days => $2::int)), 'overdue_causes', '{"invoice": true}'::jsonb) WHERE id = $1`,
			id, overdueDays)
		return id
	}
	var grace = 3
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT value::int FROM config WHERE key = 'billing.grace_days'`).Scan(&grace)
	adminOv1 := adminOv(grace)     // 欠费刚满宽限期：线路保留 1 天也还没到
	adminOv5 := adminOv(grace + 2) // 欠费过了宽限期 2 天：保留 1 天到了，保留 3 天没到

	// 没改保留天数、没关续费：不提示
	name := "影响面-改名"
	imp, fl := route_service.UpdateWithImpact(f.Ctx, r, route_service.Input{Name: &name})
	if fl != nil || imp.RetainDaysChanged || imp.RenewClosed || len(imp.Notices) != 0 || imp.ActiveInstances != 8 || imp.RetainDaysEffective != 7 {
		t.Fatalf("只改名字不该有提示: %+v %+v", imp, fl)
	}
	// 保留天数 跟随全站(7) → 3：过期 5 天的那台超期，1 台
	imp, fl = route_service.UpdateWithImpact(f.Ctx, r, route_service.Input{RetainDays: route_service.NullableInt{Set: true, Valid: true, Value: 3}})
	if fl != nil || !imp.RetainDaysChanged || imp.RetainDaysEffective != 3 || imp.WillTerminate != 1 || len(imp.Notices) != 1 {
		t.Fatalf("改成 3 天应提示 1 台会被终止: %+v %+v", imp, fl)
	}
	// 3 → 1：过期 2 天、过期 5 天、欠费暂停 2 天、管理员暂停又欠费过了宽限期 2 天的，共 4 台
	// （管理员手动暂停的不算；管理员暂停 9 天、欠费刚满宽限期的也不算）
	imp, fl = route_service.UpdateWithImpact(f.Ctx, r, route_service.Input{RetainDays: route_service.NullableInt{Set: true, Valid: true, Value: 1}})
	if fl != nil || imp.WillTerminate != 4 || imp.RetainDaysEffective != 1 || len(imp.Notices) != 1 || !strings.Contains(imp.Notices[0], "4 台") {
		t.Fatalf("改成 1 天应提示 4 台会被终止: %+v %+v", imp, fl)
	}
	t.Logf("保留天数提示：%s", imp.Notices[0])
	// 原样再存一次（没变）：不再提示
	if imp, _ = route_service.UpdateWithImpact(f.Ctx, r, route_service.Input{RetainDays: route_service.NullableInt{Set: true, Valid: true, Value: 1}}); imp.RetainDaysChanged || len(imp.Notices) != 0 {
		t.Fatalf("保留天数没变不该提示: %+v", imp)
	}

	// 关「续费」：已到期开着自动续费的 1 台下一轮转过期；另有 1 台开着自动续费的以后到期时同样处理
	imp, fl = route_service.SetSwitchesWithImpact(f.Ctx, r, route_service.SwitchesInput{AllowRenew: boolPtr(false)})
	if fl != nil || !imp.RenewClosed || imp.WillExpire != 1 || imp.AutoRenewInstances != 2 || len(imp.Notices) != 2 {
		t.Fatalf("关续费应提示 1 台转过期、共 2 台开着自动续费: %+v %+v", imp, fl)
	}
	for _, n := range imp.Notices {
		t.Logf("关续费提示：%s", n)
	}
	// 已经关着再关、拨别的开关：不提示
	if imp, _ = route_service.SetSwitchesWithImpact(f.Ctx, r, route_service.SwitchesInput{AllowRenew: boolPtr(false), ShowFront: boolPtr(false)}); imp.RenewClosed || len(imp.Notices) != 0 {
		t.Fatalf("续费本来就关着不该再提示: %+v", imp)
	}

	// 出账引擎真跑一轮：结果和提示的台数一致
	cfg := &config.BillingConfig{RetainDays: 7, GraceDays: 3}
	runBillingCycleCheck(f.Ctx, cfg)
	runOverdueCheck(f.Ctx, cfg)
	want := map[int64]int16{exp2: 4, exp5: 4, ov2: 4, adminSusp: 2, running: 1, due: 3, otherExp: 3, adminOv1: 2, adminOv5: 4}
	names := map[int64]string{exp2: "过期 2 天", exp5: "过期 5 天", ov2: "欠费暂停 2 天", adminSusp: "管理员手动暂停", running: "运行中未到期",
		due: "自动续费已到期", otherExp: "别的线路过期 5 天", adminOv1: "管理员暂停、欠费刚满宽限期", adminOv5: "管理员暂停、欠费过了宽限期 2 天"}
	terminated := 0
	for id, st := range want {
		got, _, _ := siState(f.Ctx, id)
		if got != st {
			t.Errorf("%s：出账后状态 %d，想要 %d", names[id], got, st)
		}
		if got == 4 {
			terminated++
		}
	}
	if terminated != 4 {
		t.Errorf("出账引擎实际终止 %d 台，提示说 4 台", terminated)
	}
}
