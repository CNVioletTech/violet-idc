package billing_engine

// 自动续费提前 24 小时扣、到期处理每分钟跑（#116，黑龙云 ID66）。
//
// 客户界面写的是「到期前从余额扣款」，后端以前是到期后第一个 00:05 才扣：开着自动续费、余额也够，
// 到期那几个小时机器照样被上游停掉。现在：
//   - 开着自动续费、线路没停续费的：到期前 24 小时内就扣费续一个周期，从原到期时间接着算；
//   - 没开自动续费的、线路停了续费的：照旧到期才置过期并停机，现在每分钟一轮，所以到期一分钟内停。
//
// 只连测试库（APP_DATABASE_URL），连不上就跳过；上游用 lifecycle_autorenew_test.go 的假渠道 renewFake 计数。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/suspendreason"
)

// aheadFx 一个租户 + 现金账户 + 一个走假渠道的商品（月付方案：商品价 50、续费价 48）。
type aheadFx struct {
	t      *testing.T
	ctx    context.Context
	sfx    string
	tenant int64
	acct   int64
	pid    int64
	cfg    *config.BillingConfig
}

func newAheadFx(t *testing.T, balance string) *aheadFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(ctx, renewFakeName, true); err != nil {
		t.Fatal(err)
	}
	f := &aheadFx{t: t, ctx: ctx, sfx: fmt.Sprintf("%d", time.Now().UnixNano()),
		cfg: &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}}
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "ahead-u-"+f.sfx)
	f.tenant = f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'ahead') RETURNING id`, uid)
	f.acct = f.id(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'cash', 'CNY', 'ahead cash', $2, 0, $2, 0, 0, 1, 1) RETURNING id`, f.tenant, balance)
	cat := f.id(`INSERT INTO product_categories (name, code) VALUES ('ahead', $1) RETURNING id`, "ahead-cat-"+f.sfx)
	crt := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'ahead', $2) RETURNING id`, "ahead-crt-"+f.sfx, renewFakeName)
	f.pid = f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'ahead', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "ahead-p-"+f.sfx)
	plan := f.id(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, renewal_price, currency, priority, status, extra)
		VALUES ($1, '月付', 'prepaid', 'monthly', 50, 48, 'CNY', 0, 1, '{}'::jsonb) RETURNING id`, f.pid)
	t.Cleanup(func() {
		pool := globals.DB.Pool
		for _, q := range []string{
			`DELETE FROM provision_tasks WHERE tenant_id = $1`,
			`DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`,
			`DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`,
			`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id = $1)`,
			`DELETE FROM transaction_records WHERE tenant_id = $1`,
			`DELETE FROM tenant_messages WHERE tenant_id = $1`,
			`DELETE FROM notification_logs WHERE tenant_id = $1`,
			`DELETE FROM service_instances WHERE tenant_id = $1`,
			`DELETE FROM asset_accounts WHERE tenant_id = $1`,
		} {
			_, _ = pool.Exec(ctx, q, f.tenant)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE id = $1`, plan)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, f.pid)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, f.tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	return f
}

func (f *aheadFx) id(sql string, args ...any) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (f *aheadFx) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := globals.DB.Pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// inst 一台运行中的月付预付费实例（现价 50），挂在假渠道上；extra 为空时给 '{}'。
func (f *aheadFx) inst(name string, autoRenew bool, expires time.Time, specs, extra string) (int64, string) {
	f.t.Helper()
	if specs == "" {
		specs = "{}"
	}
	if extra == "" {
		extra = "{}"
	}
	id := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
	                   billing_status, current_price, auto_renew, expires_at, next_billing_at, current_cycle_end, extra)
		VALUES ($1, $2, $3, $4::jsonb, 1, 'prepaid', 'monthly', 'normal', 50, $5, $6, $6, $6, $7::jsonb) RETURNING id`,
		f.tenant, f.pid, name, specs, autoRenew, expires, extra)
	ext := "ahead-" + name + "-" + f.sfx
	f.exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, 0, $3, 'active')`, id, renewFakeName, ext)
	return id, ext
}

type aheadRow struct {
	status  int16
	billing string
	expires time.Time
	specs   string
	price   string
	extra   string
}

func (f *aheadFx) row(id int64) aheadRow {
	f.t.Helper()
	var r aheadRow
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT status, COALESCE(billing_status, ''), expires_at, specs::text,
		current_price::numeric::text, COALESCE(extra, '{}'::jsonb)::text FROM service_instances WHERE id = $1`, id).
		Scan(&r.status, &r.billing, &r.expires, &r.specs, &r.price, &r.extra); err != nil {
		f.t.Fatalf("读实例 %d: %v", id, err)
	}
	return r
}

func (f *aheadFx) balance() string {
	f.t.Helper()
	var s string
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT balance::numeric(20,2)::text FROM asset_accounts WHERE id = $1`, f.acct).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

// charges 这台实例的自动续费扣款流水笔数。
func (f *aheadFx) charges(id int64) int {
	f.t.Helper()
	var n int
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM asset_transactions WHERE related_type = 'renewal' AND related_id = $1`, id).Scan(&n)
	return n
}

func (f *aheadFx) run() { runBillingCycleCheck(f.ctx, f.cfg) }

// 验收 1：开自动续费、余额够。到期前 23 小时跑：续上，从原到期时间加一个周期，扣续费价，上游续费 1 次；
// 到期前 25 小时跑：不动。
func TestAutoRenewChargesWithin24hBeforeExpiry(t *testing.T) {
	f := newAheadFx(t, "100")
	now := time.Now()
	due23 := now.Add(23 * time.Hour).Truncate(time.Second)
	due25 := now.Add(25 * time.Hour).Truncate(time.Second)
	in23, ext23 := f.inst("in23h", true, due23, "", "")
	in25, ext25 := f.inst("in25h", true, due25, "", "")

	f.run()

	r := f.row(in23)
	if want := due23.AddDate(0, 1, 0); !r.expires.Equal(want) || r.status != 1 || r.billing != "normal" {
		t.Errorf("到期前 23 小时应续上、从原到期时间加一个月到 %s，得到 expires=%s status=%d billing=%s",
			want.Format(time.DateTime), r.expires.Local().Format(time.DateTime), r.status, r.billing)
	}
	if got := f.balance(); got != "52.00" {
		t.Errorf("应按续费价 48 扣（100 → 52），余额 %s", got)
	}
	if n := renewFakeCount("renew", ext23); n != 1 {
		t.Errorf("提前续上以后应同步上游续费 1 次，得到 %d 次", n)
	}
	r = f.row(in25)
	if !r.expires.Equal(due25) || f.charges(in25) != 0 || renewFakeCount("renew", ext25) != 0 {
		t.Errorf("到期前 25 小时不该动：expires=%s 扣款 %d 笔 上游续费 %d 次",
			r.expires.Local().Format(time.DateTime), f.charges(in25), renewFakeCount("renew", ext25))
	}

	// 同一轮再跑一次（每分钟一轮）：已经续到一个月后，不能再扣
	f.run()
	if n := f.charges(in23); n != 1 {
		t.Errorf("续上以后下一轮不该再扣，扣款 %d 笔", n)
	}
}

// 验收 2：没开自动续费。到期前跑不动；到期后跑：已过期，并且停机。
func TestNoAutoRenewExpiresOnlyAfterExpiry(t *testing.T) {
	f := newAheadFx(t, "100")
	soon := time.Now().Add(time.Hour).Truncate(time.Second)
	id, ext := f.inst("manual", false, soon, "", "")

	f.run()
	if r := f.row(id); r.status != 1 || renewFakeCount("suspend", ext) != 0 {
		t.Errorf("没开自动续费、还没到期：不该动，得到 status=%d 上游停机 %d 次", r.status, renewFakeCount("suspend", ext))
	}

	past := time.Now().Add(-time.Minute).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, id, past)
	f.run()
	if r := f.row(id); r.status != 3 || renewFakeCount("suspend", ext) != 1 || f.charges(id) != 0 {
		t.Errorf("没开自动续费、到期 1 分钟：应已过期并停机、不扣钱，得到 status=%d 上游停机 %d 次 扣款 %d 笔",
			r.status, renewFakeCount("suspend", ext), f.charges(id))
	}
}

// 验收 8：所在线路停了续费、开着自动续费。到期前不动（不能被提前置过期），到期后置过期。
func TestRouteRenewClosedNotExpiredEarly(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("ahead")
	acct := f.ID(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'cash', 'CNY', 'ahead cash', 100, 0, 100, 0, 0, 1, 1) RETURNING id`, tid)
	f.Later(fmt.Sprintf(`DELETE FROM asset_accounts WHERE id = %d`, acct))
	zone := f.Zone(f.Region("西南"), "成都三区", 0)
	closed := f.Route(zone, "停止续费-提前", nil)
	if fl := route_service.SetSwitches(f.Ctx, closed, route_service.SwitchesInput{AllowRenew: boolPtr(false)}); fl != nil {
		t.Fatal(fl)
	}
	p := f.Product("manual", nil, "10.00")
	id := f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price,
		purchased_at, expires_at, billing_status, auto_renew)
		VALUES ($1, $2, '线路停续费', '{}'::jsonb, 1, 'prepaid', 'monthly', 10, NOW() - interval '60 days', NOW() + interval '1 hour', 'normal', true)
		RETURNING id`, tid, p)
	f.Exec(`INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id) VALUES ($1, $2, $3)`, id, closed, zone)
	f.Later(fmt.Sprintf(`DELETE FROM service_instances WHERE id = %d`, id))
	f.Later(fmt.Sprintf(`DELETE FROM service_instance_routes WHERE service_instance_id = %d`, id))

	cfg := &config.BillingConfig{RetainDays: 7, GraceDays: 3}
	runBillingCycleCheck(f.Ctx, cfg)
	if st, billing, _ := siState(f.Ctx, id); st != 1 || billing != "normal" {
		t.Errorf("线路停了续费、还没到期：不该动，得到 status=%d billing=%s", st, billing)
	}
	f.Exec(`UPDATE service_instances SET expires_at = NOW() - interval '1 minute' WHERE id = $1`, id)
	runBillingCycleCheck(f.Ctx, cfg)
	if st, billing, _ := siState(f.Ctx, id); st != 3 || billing != "normal" {
		t.Errorf("线路停了续费、到期以后：应置过期，得到 status=%d billing=%s", st, billing)
	}
	var charged int
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT COUNT(*) FROM asset_transactions WHERE related_id = $1`, id).Scan(&charged)
	if charged != 0 {
		t.Errorf("线路停了续费不该扣钱，得到 %d 笔", charged)
	}
}

// triedAt 上次自动续费扣款失败的时间（extra.auto_renew_tried_at），没有返回空串。
func (f *aheadFx) triedAt(id int64) string {
	f.t.Helper()
	var s string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(extra->>'auto_renew_tried_at', '') FROM service_instances WHERE id = $1`, id).Scan(&s)
	return s
}

// 验收 3：余额不够。到期前跑两次（间隔不到 1 小时）：只试一次、不扣钱、不标欠费、不停机；
// 到期那一刻一定再试一次，还不够就标欠费；欠费中的重试至多每小时一次。
func TestAutoRenewAheadInsufficientBalance(t *testing.T) {
	f := newAheadFx(t, "10")
	due := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	id, ext := f.inst("poor", true, due, "", "")

	f.run()
	first := f.triedAt(id)
	r := f.row(id)
	if first == "" || r.status != 1 || r.billing != "normal" || !r.expires.Equal(due) {
		t.Fatalf("到期前余额不够：应记下这次尝试、不标欠费、不停机，得到 tried_at=%q status=%d billing=%s expires=%s",
			first, r.status, r.billing, r.expires.Local().Format(time.DateTime))
	}
	f.run() // 下一分钟：不到 1 小时，不再试
	if got := f.triedAt(id); got != first {
		t.Errorf("失败后不到 1 小时不该再试：tried_at %q → %q", first, got)
	}
	if f.balance() != "10.00" || f.charges(id) != 0 || renewFakeCount("suspend", ext) != 0 {
		t.Errorf("余额不够不该扣钱、不该停机：余额 %s 扣款 %d 笔 上游停机 %d 次", f.balance(), f.charges(id), renewFakeCount("suspend", ext))
	}

	// 时间往后拨：上次失败在 10 分钟前（到期之前、不到 1 小时），1 分钟前到期了。
	// 到期那一刻一定再试一次，还不够 → 照现有流程标欠费
	past := time.Now().Add(-time.Minute).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2, next_billing_at = $2, current_cycle_end = $2,
		extra = jsonb_set(extra, '{auto_renew_tried_at}', to_jsonb(NOW() - interval '10 minutes')) WHERE id = $1`, id, past)
	first = f.triedAt(id)
	f.run()
	atExpiry := f.triedAt(id)
	if r := f.row(id); r.billing != "overdue" || atExpiry == first {
		t.Fatalf("到期那一刻应再试一次并标欠费，得到 billing=%s tried_at %q → %q", r.billing, first, atExpiry)
	}
	// 欠费中：不到 1 小时不再试
	f.run()
	if got := f.triedAt(id); got != atExpiry {
		t.Errorf("欠费中的重试至多每小时一次：tried_at %q → %q", atExpiry, got)
	}

	// 客户充了钱，过了 1 小时：重试成功，从原到期时间续上，欠费恢复，失败记录清掉
	f.exec(`UPDATE asset_accounts SET balance = 100 WHERE id = $1`, f.acct)
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{auto_renew_tried_at}', to_jsonb(NOW() - interval '61 minutes')) WHERE id = $1`, id)
	f.run()
	r = f.row(id)
	if want := past.AddDate(0, 1, 0); !r.expires.Equal(want) || r.billing != "normal" || f.triedAt(id) != "" || f.balance() != "52.00" {
		t.Errorf("隔 1 小时重试应续上：expires=%s（想要 %s）billing=%s tried_at=%q 余额 %s",
			r.expires.Local().Format(time.DateTime), want.Format(time.DateTime), r.billing, f.triedAt(id), f.balance())
	}
}

// 验收 3 的提醒部分（#116 R4）：余额不够的自动续费，每台每个周期只提醒一次（用失败时的到期时间去重）——
// 到期前每小时重试、到期那一刻再试都失败，客户也只收到一条「自动续费扣款失败」。
func TestAutoRenewFailedNotifiesOncePerCycle(t *testing.T) {
	f := newAheadFx(t, "10")
	due := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	id, _ := f.inst("notice", true, due, "", "")

	f.run()
	f.run()
	// 1 小时后又试了一次
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{auto_renew_tried_at}', to_jsonb(NOW() - interval '61 minutes')) WHERE id = $1`, id)
	f.run()
	if n := f.failNotices(); n != 1 {
		t.Errorf("到期前失败了两次（隔 1 小时），应只提醒一次，得到 %d 条", n)
	}
	// 到期那一刻再试一次。测试里只能把到期日往前拨来模拟时间流逝，去重键（到期时间）跟着变了，所以这里会再提醒一条；
	// 真实情况下到期日没变，到期那次失败不会再提醒
	past := time.Now().Add(-time.Minute).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2,
		extra = jsonb_set(extra, '{auto_renew_tried_at}', to_jsonb(NOW() - interval '10 minutes')) WHERE id = $1`, id, past)
	f.run()
	if r := f.row(id); r.billing != "overdue" {
		t.Fatalf("前置不成立：到期后应已标欠费，得到 %s", r.billing)
	}

	rows, err := globals.DB.Pool.Query(f.ctx, `SELECT title, content FROM tenant_messages WHERE tenant_id = $1 AND event = 'service.auto_renew_failed' ORDER BY id`, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	var msgs []string
	for rows.Next() {
		var title, content string
		_ = rows.Scan(&title, &content)
		msgs = append(msgs, title+"\n"+content)
	}
	rows.Close()
	if len(msgs) != 2 {
		t.Fatalf("到期前一条、到期那一刻（到期日被拨过）一条，共 2 条，得到 %d 条：%q", len(msgs), msgs)
	}
	// 欠费中每小时重试：到期日不变，不再提醒
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{auto_renew_tried_at}', to_jsonb(NOW() - interval '61 minutes')) WHERE id = $1`, id)
	f.run()
	if n := f.failNotices(); n != 2 {
		t.Errorf("欠费中重试失败不该再提醒（同一个到期日），得到 %d 条", n)
	}
	for _, want := range []string{"notice", "48.00", "10.00", due.Format("2006-01-02 15:04")} {
		if !containsStr(msgs[0], want) {
			t.Errorf("提醒里应有 %q：%q", want, msgs[0])
		}
	}
}

// failNotices 这个租户收到的「自动续费扣款失败」站内信条数。
func (f *aheadFx) failNotices() int {
	f.t.Helper()
	var n int
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = $1 AND event = 'service.auto_renew_failed'`, f.tenant).Scan(&n)
	return n
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// 验收 4（#116 R5）：有降配暂存的提前续——续上那一刻规格不变（客户还在用当前这个周期），
// 原到期时间过了，由每分钟那一轮应用降配；到期后才续的照旧当场应用。
func TestAutoRenewAheadDefersPendingSpecs(t *testing.T) {
	f := newAheadFx(t, "100")
	pending := `{"pending_specs": {"cpu": "1"}, "pending_price": "30", "pending_since": "2026-12-01T10:00:00+08:00"}`
	due := time.Now().Add(23 * time.Hour).Truncate(time.Second)
	ahead, ext := f.inst("defer", true, due, `{"cpu": "2"}`, pending)
	past := time.Now().Add(-time.Minute).Truncate(time.Second)
	late, _ := f.inst("late", true, past, `{"cpu": "2"}`, pending)

	f.run()
	r := f.row(ahead)
	if want := due.AddDate(0, 1, 0); !r.expires.Equal(want) {
		t.Fatalf("前置不成立：应提前续上到 %s，得到 %s", want.Format(time.DateTime), r.expires.Local().Format(time.DateTime))
	}
	if !containsStr(r.specs, `"cpu": "2"`) || r.price != "50.00" || !containsStr(r.extra, "pending_specs") {
		t.Errorf("提前续上那一刻不该应用降配：specs=%s price=%s extra=%s", r.specs, r.price, r.extra)
	}
	if n := renewFakeCount("changeplan", ext); n != 0 {
		t.Errorf("提前续上那一刻不该去上游变配，得到 %d 次", n)
	}
	if lr := f.row(late); !containsStr(lr.specs, `"cpu": "1"`) || lr.price != "30.00" || containsStr(lr.extra, "pending_specs") {
		t.Errorf("到期后才续的应当场应用降配：specs=%s price=%s extra=%s", lr.specs, lr.price, lr.extra)
	}

	// 还没到原到期时间：再跑一轮也不动
	f.run()
	if r := f.row(ahead); !containsStr(r.specs, `"cpu": "2"`) {
		t.Errorf("原到期时间还没到，不该应用降配：specs=%s", r.specs)
	}

	// 原到期时间过了（把记下的生效时间拨到 1 分钟前）：这一轮应用降配，并同步上游
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{pending_defer,at}', to_jsonb(NOW() - interval '1 minute')) WHERE id = $1`, ahead)
	f.run()
	r = f.row(ahead)
	if !containsStr(r.specs, `"cpu": "1"`) || r.price != "30.00" || containsStr(r.extra, "pending_") {
		t.Errorf("原到期时间过了应应用降配：specs=%s price=%s extra=%s", r.specs, r.price, r.extra)
	}
	if n := renewFakeCount("changeplan", ext); n != 1 {
		t.Errorf("应用降配后应去上游变配 1 次，得到 %d 次", n)
	}
	if want := due.AddDate(0, 1, 0); !r.expires.Equal(want) || f.charges(ahead) != 1 {
		t.Errorf("应用降配不该再动到期时间 / 再扣钱：expires=%s 扣款 %d 笔", r.expires.Local().Format(time.DateTime), f.charges(ahead))
	}
}

// R5 的两个边角：老数据的暂存没有 pending_since 也照样在原到期时间后生效；
// 提前续以后客户又提了一次降配（pending_since 变了）——新的那份没按降配价收过钱，留到下一次续费再生效。
func TestDeferredPendingSpecsEdgeCases(t *testing.T) {
	f := newAheadFx(t, "100")
	due := time.Now().Add(23 * time.Hour).Truncate(time.Second)
	legacy, _ := f.inst("legacy", true, due, `{"cpu": "2"}`, `{"pending_specs": {"cpu": "1"}, "pending_price": "30"}`)
	changed, _ := f.inst("changed", true, due, `{"cpu": "2"}`,
		`{"pending_specs": {"cpu": "1"}, "pending_price": "30", "pending_since": "2026-12-01T10:00:00+08:00"}`)
	f.run()
	// 提前续以后又提了一次降配
	f.exec(`UPDATE service_instances SET extra = extra || '{"pending_specs": {"cpu": "1"}, "pending_price": "20", "pending_since": "2026-12-14T12:00:00+08:00"}'::jsonb WHERE id = $1`, changed)
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{pending_defer,at}', to_jsonb(NOW() - interval '1 minute')) WHERE id IN ($1, $2)`, legacy, changed)
	f.run()
	if r := f.row(legacy); !containsStr(r.specs, `"cpu": "1"`) || containsStr(r.extra, "pending_") {
		t.Errorf("没有 pending_since 的暂存也应在原到期时间后生效：specs=%s extra=%s", r.specs, r.extra)
	}
	if r := f.row(changed); !containsStr(r.specs, `"cpu": "2"`) || !containsStr(r.extra, "pending_specs") || containsStr(r.extra, "pending_defer") {
		t.Errorf("提前续以后新提的降配要等下一次续费：specs=%s extra=%s", r.specs, r.extra)
	}
}

// R7：保留天数从「被标成已过期的那一刻」算（extra.expired_since），不再从到期日算——
// 到期很久才被置过期的（迁移时就已过期、停过到期处理的站），不会一置过期就被回收、被上游释放。
func TestExpiredRetentionCountsFromExpiryMark(t *testing.T) {
	f := newAheadFx(t, "0")
	f.retainDays7()
	longAgo := time.Now().Add(-30 * 24 * time.Hour).Truncate(time.Second)
	id, ext := f.inst("old", false, longAgo, "", "")

	f.run()
	r := f.row(id)
	if r.status != 3 || !containsStr(r.extra, "expired_since") || renewFakeCount("suspend", ext) != 1 {
		t.Fatalf("到期 30 天才处理：应置过期、记下标过期时间、停机，得到 status=%d extra=%s 停机 %d 次", r.status, r.extra, renewFakeCount("suspend", ext))
	}
	f.run()
	if r := f.row(id); r.status != 3 || renewFakeCount("terminate", ext) != 0 {
		t.Errorf("刚标过期，保留期（7 天）内不该回收：status=%d 上游退订 %d 次", r.status, renewFakeCount("terminate", ext))
	}
	// 标过期已经 8 天：过了保留期，回收
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{expired_since}', to_jsonb(NOW() - interval '8 days')) WHERE id = $1`, id)
	f.run()
	if r := f.row(id); r.status != 4 || renewFakeCount("terminate", ext) != 1 {
		t.Errorf("标过期 8 天、过了保留期：应终止并去上游退订，得到 status=%d 上游退订 %d 次", r.status, renewFakeCount("terminate", ext))
	}
}

// retainDays7 全站保留天数固定成 7（系统配置优先于环境变量），结束后恢复。
func (f *aheadFx) retainDays7() {
	var prev *string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT value FROM config WHERE key = 'billing.retain_days'`).Scan(&prev)
	f.exec(`INSERT INTO config (key, value, description, title, user_visible, type) VALUES ('billing.retain_days', '7', 'fix2621', 'fix2621', false, 'number')
		ON CONFLICT (key) DO UPDATE SET value = '7'`)
	f.t.Cleanup(func() {
		if prev != nil {
			_, _ = globals.DB.Pool.Exec(context.Background(), `UPDATE config SET value = $1 WHERE key = 'billing.retain_days'`, *prev)
		} else {
			_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM config WHERE key = 'billing.retain_days'`)
		}
	})
}

// 验收 7（#116 R8）：已经迁完的站升级。迁移时就被标成已过期（魔方里 Active、迁移那一刻已过到期时间）、
// 之后再没被到期处理动过的，升级时把「标过期时间」补成升级那一刻：不改状态、不扣钱、不去上游，
// 下一次到期处理不会把它回收，重新有完整的保留期。
// 判断依据：迁移登记（migration_links）的写入时间就是迁移那一刻，到期日不晚于它、来源状态是 Active、现在仍是已过期、还没有标过期时间。
func TestUpgradeGivesMigratedExpiredFullRetention(t *testing.T) {
	f := newAheadFx(t, "100")
	f.retainDays7()
	now := time.Now()
	srcBase := now.UnixNano() % 1e12
	migrated := func(name string, expiresAgo, migratedAgo time.Duration, sourceStatus string) (int64, string) {
		id, ext := f.inst(name, true, now.Add(-expiresAgo).Truncate(time.Second), "",
			fmt.Sprintf(`{"source": "mofang3", "source_id": %d, "source_status": %q}`, srcBase, sourceStatus))
		f.exec(`UPDATE service_instances SET status = 3 WHERE id = $1`, id)
		f.exec(`INSERT INTO migration_links (job_id, source_system, source_table, source_id, target_table, target_id, kind, created_at)
			VALUES (0, 'mofang3', 'host', $1, 'service_instances', $2, 'created', $3)`, srcBase, id, now.Add(-migratedAgo))
		srcBase++
		return id, ext
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM migration_links WHERE target_table = 'service_instances'
			AND target_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, f.tenant)
	})
	// 迁移那一刻（10 天前）就已经过期 10 天：升级后补标过期时间，不回收
	atMigration, extAt := migrated("at-migration", 20*24*time.Hour, 10*24*time.Hour, "Active")
	// 迁移以后才过期、已被老版本的到期处理置过期：不是这一类，照旧按到期日回收
	afterMigration, _ := migrated("after-migration", 20*24*time.Hour, 30*24*time.Hour, "Active")
	// 迁移时是暂停的，后来被老版本的到期处理置过期：动过了，不是这一类
	suspended, _ := migrated("suspended", 20*24*time.Hour, 10*24*time.Hour, "Suspended")

	if err := globals.RunLegacyFixups(f.ctx, globals.DB.Pool); err != nil {
		t.Fatalf("升级迁移失败: %v", err)
	}
	f.run()

	r := f.row(atMigration)
	if r.status != 3 || !containsStr(r.extra, "expired_since") {
		t.Errorf("迁移时就已过期的：升级后应补标过期时间、仍是已过期、下一次到期处理不回收，得到 status=%d extra=%s", r.status, r.extra)
	}
	if f.balance() != "100.00" || f.charges(atMigration) != 0 || renewFakeCount("renew", extAt)+renewFakeCount("suspend", extAt)+renewFakeCount("terminate", extAt) != 0 {
		t.Errorf("补保留期不扣钱、不去上游：余额 %s 扣款 %d 笔 上游续费/停机/退订 %d/%d/%d 次", f.balance(), f.charges(atMigration),
			renewFakeCount("renew", extAt), renewFakeCount("suspend", extAt), renewFakeCount("terminate", extAt))
	}
	for name, id := range map[string]int64{"迁移以后才过期的": afterMigration, "迁移时是暂停的": suspended} {
		if r := f.row(id); r.status != 4 {
			t.Errorf("%s不是这一类，照旧按到期日回收（过期 20 天 > 7 天），得到 status=%d extra=%s", name, r.status, r.extra)
		}
	}
	// 再启动一次：已经补过的不再改（标过期时间不往后挪）
	var since1, since2 string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT extra->>'expired_since' FROM service_instances WHERE id = $1`, atMigration).Scan(&since1)
	if err := globals.RunLegacyFixups(f.ctx, globals.DB.Pool); err != nil {
		t.Fatal(err)
	}
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT extra->>'expired_since' FROM service_instances WHERE id = $1`, atMigration).Scan(&since2)
	if since1 == "" || since1 != since2 {
		t.Errorf("升级迁移再跑一次不该改已补过的标过期时间：%q → %q", since1, since2)
	}
}

// 复核补丁（#116 R2）：周期短于 2 天的（迁移数据里有预付费按小时的），提前 24 小时会续一期以后新到期日还在 24 小时内，
// 下一分钟又续一期，一路连扣。每台的提前量 = min(24 小时, 一个周期的一半)。
func TestAutoRenewAheadCappedByHalfCycle(t *testing.T) {
	f := newAheadFx(t, "100")
	hourly := func(name string, expires time.Time) (int64, string) {
		id := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, auto_renew, expires_at, next_billing_at, current_cycle_end, extra)
			VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'hourly', 'normal', 1, true, $4, $4, $4, '{}'::jsonb) RETURNING id`,
			f.tenant, f.pid, name, expires)
		ext := "ahead-" + name + "-" + f.sfx
		f.exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, renewFakeName, ext)
		return id, ext
	}
	now := time.Now()
	in2h := now.Add(2 * time.Hour).Truncate(time.Second)
	in20m := now.Add(20 * time.Minute).Truncate(time.Second)
	far, extFar := hourly("hourly-2h", in2h)
	near, extNear := hourly("hourly-20m", in20m)

	f.run()
	if r := f.row(far); !r.expires.Equal(in2h) || f.charges(far) != 0 || renewFakeCount("renew", extFar) != 0 {
		t.Errorf("按小时的、到期前 2 小时：提前量只有半个周期（30 分钟），不该续，得到 expires=%s 扣款 %d 笔 上游续费 %d 次",
			r.expires.Local().Format(time.DateTime), f.charges(far), renewFakeCount("renew", extFar))
	}
	if r := f.row(near); !r.expires.Equal(in20m.Add(time.Hour)) || f.charges(near) != 1 {
		t.Errorf("按小时的、到期前 20 分钟：应续一期到 %s，得到 expires=%s 扣款 %d 笔",
			in20m.Add(time.Hour).Format(time.DateTime), r.expires.Local().Format(time.DateTime), f.charges(near))
	}
	f.run() // 紧接着下一分钟
	if r := f.row(near); !r.expires.Equal(in20m.Add(time.Hour)) || f.charges(near) != 1 || renewFakeCount("renew", extNear) != 1 {
		t.Errorf("续上一期以后紧接着再跑不该再续：expires=%s 扣款 %d 笔 上游续费 %d 次",
			r.expires.Local().Format(time.DateTime), f.charges(near), renewFakeCount("renew", extNear))
	}
}

// 验收 9（#116 R10）：迁移时就已过期（迁移登记写入那一刻到期日已经过了）、迁过来以后还没续过的，第一次被到期处理碰到时，
// 不管开没开自动续费都按「没开」走：置过期、停机、记标过期时间；不扣钱、不去上游续费、不发「扣款失败」提醒。
// 上游可能早把机器删了，扣了钱续不上只能人工退款。迁移时没过期的、迁移以后续过费的，自动续费照常（不能被误伤）。
func TestMigratedExpiredNotAutoCharged(t *testing.T) {
	f := newAheadFx(t, "100")
	f.retainDays7()
	now := time.Now()
	srcBase := now.UnixNano() % 1e12
	migrated := func(f *aheadFx, name string, expires time.Time, migratedAt time.Time, extra string) (int64, string) {
		id, ext := f.inst(name, true, expires.Truncate(time.Second), "", extra)
		f.exec(`INSERT INTO migration_links (job_id, source_system, source_table, source_id, target_table, target_id, kind, created_at)
			VALUES (0, 'mofang3', 'host', $1, 'service_instances', $2, 'created', $3)`, srcBase, id, migratedAt)
		srcBase++
		t.Cleanup(func() {
			_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM migration_links WHERE target_table = 'service_instances' AND target_id = $1`, id)
		})
		return id, ext
	}
	hourAgo := now.Add(-time.Hour)
	// 魔方里 Active、迁移那一刻（1 小时前）已经过期 30 天：落成运行中
	active, extA := migrated(f, "mig-active", now.Add(-30*24*time.Hour), hourAgo, `{"source": "mofang3", "source_status": "Active"}`)
	// 魔方里暂停、迁移时也已过期：落成已暂停（带迁移暂停原因）
	susp, extS := migrated(f, "mig-suspended", now.Add(-30*24*time.Hour), hourAgo,
		`{"source": "mofang3", "source_status": "Suspended", "suspension": `+suspendreason.JSON(suspendreason.CodeMigrated, "")+`}`)
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - interval '30 days' WHERE id = $1`, susp)
	// 迁移时没过期、23 小时后到期：照常提前续
	fresh, extF := migrated(f, "mig-fresh", now.Add(23*time.Hour), hourAgo, `{"source": "mofang3", "source_status": "Active"}`)
	// 40 天前迁过来、之后续过费，1 分钟前又到期：照常续
	renewedDue := now.Add(-time.Minute).Truncate(time.Second)
	renewed, extR := migrated(f, "mig-renewed", renewedDue, now.Add(-40*24*time.Hour), `{"source": "mofang3", "source_status": "Active"}`)

	start := time.Now().Add(-time.Second)
	f.run()

	for name, c := range map[string]struct {
		id  int64
		ext string
	}{"迁移时 Active 已过期": {active, extA}, "迁移时暂停且已过期": {susp, extS}} {
		r := f.row(c.id)
		var since time.Time
		_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT (extra->>'expired_since')::timestamptz FROM service_instances WHERE id = $1`, c.id).Scan(&since)
		if r.status != 3 || since.Before(start) || since.After(time.Now()) {
			t.Errorf("%s、开着自动续费：第一次到期处理应置过期、标过期时间是这一刻，得到 status=%d expired_since=%s", name, r.status, since.Local().Format(time.DateTime))
		}
		if f.charges(c.id) != 0 || renewFakeCount("renew", c.ext) != 0 || renewFakeCount("suspend", c.ext) != 1 {
			t.Errorf("%s：不扣钱、不去上游续费、停机 1 次，得到扣款 %d 笔 上游续费 %d 次 停机 %d 次", name,
				f.charges(c.id), renewFakeCount("renew", c.ext), renewFakeCount("suspend", c.ext))
		}
		if containsStr(r.extra, "auto_renew_tried_at") || containsStr(r.extra, "auto_renew_fail_notified") {
			t.Errorf("%s：没试过扣款，不该留失败记录：extra=%s", name, r.extra)
		}
	}
	if r := f.row(fresh); !r.expires.Equal(now.Add(23*time.Hour).Truncate(time.Second).AddDate(0, 1, 0)) || f.charges(fresh) != 1 || renewFakeCount("renew", extF) != 1 {
		t.Errorf("迁移时没过期的：到期前 23 小时照常续上，得到 expires=%s 扣款 %d 笔 上游续费 %d 次",
			r.expires.Local().Format(time.DateTime), f.charges(fresh), renewFakeCount("renew", extF))
	}
	if r := f.row(renewed); !r.expires.Equal(renewedDue.AddDate(0, 1, 0)) || r.status != 1 || f.charges(renewed) != 1 || renewFakeCount("renew", extR) != 1 {
		t.Errorf("迁移以后续过费、又到期的：照常自动续，得到 expires=%s status=%d 扣款 %d 笔 上游续费 %d 次",
			r.expires.Local().Format(time.DateTime), r.status, f.charges(renewed), renewFakeCount("renew", extR))
	}
	if got := f.balance(); got != "4.00" {
		t.Errorf("只扣两台正常的（100 - 48×2 = 4），余额 %s", got)
	}
	// 下一轮：保留期内不回收
	f.run()
	if r := f.row(active); r.status != 3 || renewFakeCount("terminate", extA) != 0 {
		t.Errorf("刚标过期，保留期内不该回收：status=%d 上游退订 %d 次", r.status, renewFakeCount("terminate", extA))
	}

	// 余额不够的：也不去试，不标欠费、不发「扣款失败」提醒
	g := newAheadFx(t, "0")
	poor, extP := migrated(g, "mig-poor", now.Add(-30*24*time.Hour), hourAgo, `{"source": "mofang3", "source_status": "Active"}`)
	g.run()
	if r := g.row(poor); r.status != 3 || r.billing != "normal" || g.failNotices() != 0 || g.triedAt(poor) != "" || renewFakeCount("suspend", extP) != 1 {
		t.Errorf("迁移时已过期、余额不够：应置过期停机、不标欠费、不发扣款失败提醒，得到 status=%d billing=%s 提醒 %d 条 tried_at=%q 停机 %d 次",
			r.status, r.billing, g.failNotices(), g.triedAt(poor), renewFakeCount("suspend", extP))
	}
}
