package billing_engine

// 出账引擎里的线路（第三步一期）：
//   - 验收 5：线路保留天数设成 1 天生效（过期回收、欠费终止两条路径），其他线路和没归线路的实例仍按全站 7 天；
//   - 验收 3：线路关了续费，开着自动续费的实例不扣费，按到期处理（置过期）；没关的照常尝试扣费；
//   - 到期提醒：所在线路关了续费的，提醒正文里写明「该线路已停止续费」，其余提醒和原来一样。

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

func siState(ctx context.Context, id int64) (status int16, billing, reason string) {
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status, billing_status, COALESCE(termination_reason, '') FROM service_instances WHERE id = $1`, id).
		Scan(&status, &billing, &reason)
	return
}

func TestRouteRetainDaysAndAutoRenew(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("billing")
	// 全站保留天数固定成 7（系统配置优先于环境变量），结束后恢复
	var prev *string
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT value FROM config WHERE key = 'billing.retain_days'`).Scan(&prev)
	f.Exec(`INSERT INTO config (key, value, description, title, user_visible, type) VALUES ('billing.retain_days', '7', '线路测试', '线路测试', false, 'number') ON CONFLICT (key) DO UPDATE SET value = '7'`)
	if prev != nil {
		f.Later(`UPDATE config SET value = '` + *prev + `' WHERE key = 'billing.retain_days'`)
	} else {
		f.Later(`DELETE FROM config WHERE key = 'billing.retain_days'`)
	}
	zone := f.Zone(f.Region("西南"), "成都一区", 0)
	short := f.Route(zone, "短保留", nil)
	normal := f.Route(zone, "全站保留", nil)
	closed := f.Route(zone, "停止续费", nil)
	one := int32(1)
	if fl := route_service.Update(f.Ctx, short, route_service.Input{RetainDays: route_service.NullableInt{Set: true, Valid: true, Value: one}}); fl != nil {
		t.Fatal(fl)
	}
	if fl := route_service.SetSwitches(f.Ctx, closed, route_service.SwitchesInput{AllowRenew: boolPtr(false)}); fl != nil {
		t.Fatal(fl)
	}
	p := f.Product("manual", nil, "10.00")
	mk := func(route int64, status int, billing, expires, suspended string, autoRenew bool) int64 {
		id := f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price,
			purchased_at, expires_at, suspended_at, billing_status, auto_renew)
			VALUES ($1, $2, '保留期测试', '{}'::jsonb, $3, 'prepaid', 'monthly', 10, NOW() - interval '60 days',
			        NOW() - $4::interval, NOW() - NULLIF($5, '')::interval, $6, $7) RETURNING id`,
			tid, p, status, expires, suspended, billing, autoRenew)
		if route > 0 {
			f.Exec(`INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id) VALUES ($1, $2, $3)`, id, route, zone)
		}
		return id
	}
	// 过期（status=3）2 天：短保留线路 → 终止；全站线路、没归线路 → 还在；没归线路过期 8 天 → 终止（全站 7 天）
	expShort := mk(short, 3, "normal", "2 days", "", false)
	expNormal := mk(normal, 3, "normal", "2 days", "", false)
	expPlain := mk(0, 3, "normal", "2 days", "", false)
	expPlainOld := mk(0, 3, "normal", "8 days", "", false)
	// 欠费暂停 2 天：短保留线路 → 终止；全站线路 → 还在
	ovShort := mk(short, 2, "overdue", "-20 days", "2 days", false)
	ovNormal := mk(normal, 2, "overdue", "-20 days", "2 days", false)
	// 自动续费：所在线路关了续费 → 不扣费、置过期；全站线路的照常尝试扣费（租户没余额 → 进欠费）
	autoClosed := mk(closed, 1, "normal", "1 minute", "", true)
	autoNormal := mk(normal, 1, "normal", "1 minute", "", true)

	cfg := &config.BillingConfig{RetainDays: 7, GraceDays: 3}
	runBillingCycleCheck(f.Ctx, cfg)
	runOverdueCheck(f.Ctx, cfg)

	check := func(name string, id int64, wantStatus int16, wantReason string) {
		st, _, reason := siState(f.Ctx, id)
		if st != wantStatus || (wantReason != "" && reason != wantReason) {
			t.Errorf("%s：状态 %d 原因 %q，想要 %d %q", name, st, reason, wantStatus, wantReason)
		}
	}
	check("短保留线路过期 2 天", expShort, 4, "过期终止 (到期超过 1 天未续费)")
	check("全站线路过期 2 天", expNormal, 3, "")
	check("没归线路过期 2 天", expPlain, 3, "")
	check("没归线路过期 8 天", expPlainOld, 4, "过期终止 (到期超过 7 天未续费)")
	check("短保留线路欠费暂停 2 天", ovShort, 4, "欠费终止 (暂停超过 1 天)")
	check("全站线路欠费暂停 2 天", ovNormal, 2, "")
	if st, billing, _ := siState(f.Ctx, autoClosed); st != 3 || billing != "normal" {
		t.Errorf("线路关了续费：自动续费应不扣费、置过期，得到 status=%d billing=%s", st, billing)
	}
	if st, billing, _ := siState(f.Ctx, autoNormal); st != 1 || billing != "overdue" {
		t.Errorf("线路没关续费：自动续费应照常尝试扣费（没余额进欠费），得到 status=%d billing=%s", st, billing)
	}
	var charged int
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT COUNT(*) FROM asset_transactions WHERE related_id = $1`, autoClosed).Scan(&charged)
	if charged != 0 {
		t.Errorf("关了续费的实例不该有扣费流水，得到 %d 条", charged)
	}
}

func TestRouteExpiryReminderNotice(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("remind")
	zone := f.Zone(f.Region("西北"), "西安一区", 0)
	closed := f.Route(zone, "西安电信", nil)
	if fl := route_service.SetSwitches(f.Ctx, closed, route_service.SwitchesInput{AllowRenew: boolPtr(false)}); fl != nil {
		t.Fatal(fl)
	}
	p := f.Product("manual", nil, "10.00")
	mk := func(name string, route int64) int64 {
		id := f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price,
			purchased_at, expires_at, billing_status)
			VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'monthly', 10, NOW(), date_trunc('day', NOW()) + interval '3 days 12 hours', 'normal')
			RETURNING id`, tid, p, name)
		if route > 0 {
			f.Exec(`INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id) VALUES ($1, $2, $3)`, id, route, zone)
		}
		return id
	}
	mk("停续实例-"+f.Sfx, closed)
	mk("普通实例-"+f.Sfx, 0)
	f.Later(`DELETE FROM tenant_messages WHERE tenant_id = ` + itoa(tid))
	runExpiryReminder(f.Ctx, &config.BillingConfig{})
	rows, err := globals.DB.Pool.Query(f.Ctx, `SELECT content FROM tenant_messages WHERE tenant_id = $1 AND event = 'service.expiring'`, tid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var closedMsg, plainMsg string
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		switch {
		case strings.Contains(c, "停续实例"):
			closedMsg = c
		case strings.Contains(c, "普通实例"):
			plainMsg = c
		}
	}
	if !strings.Contains(closedMsg, "已停止续费") || !strings.Contains(closedMsg, "西安电信") {
		t.Fatalf("线路停止续费的实例，提醒里要写明：%q", closedMsg)
	}
	if plainMsg == "" || strings.Contains(plainMsg, "停止续费") || strings.HasSuffix(plainMsg, "\n") {
		t.Fatalf("普通实例的提醒应和原来一样：%q", plainMsg)
	}
}

func boolPtr(b bool) *bool { return &b }

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
