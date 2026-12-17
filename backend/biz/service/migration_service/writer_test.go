package migration_service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/billing_engine"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestTierRateFromName(t *testing.T) {
	cases := map[string]string{
		"银牌代理 - 用云8折": "0.8000",
		"免预存 - 5折代理":  "0.5000",
		"金牌代理 - 用云7折": "0.7000",
		"VIP 85折":     "0.8500",
		"钻石代理 - 8.5折": "0.8500",
		"普通代理":        "1",
		"0折":          "1",
		"10折":         "1",
	}
	for name, want := range cases {
		if got := tierRateFromName(name); got != want {
			t.Errorf("%s: got %s want %s", name, got, want)
		}
	}
}

func TestIsAgentTierProduct(t *testing.T) {
	w := &writer{opt: DefaultOptions()}
	if !w.isAgentTierProduct(&migrate.Product{Type: "other", Name: "银牌代理 - 用云8折"}, "预存代理") {
		t.Fatal("other + 名称含代理 应识别为等级型")
	}
	if !w.isAgentTierProduct(&migrate.Product{Type: "dcim", Name: "钻石代理"}, "预存代理") {
		t.Fatal("分组名与商品名都含关键字 应识别")
	}
	if w.isAgentTierProduct(&migrate.Product{Type: "dcimcloud", Name: "十堰电信 - A"}, "「华中」十堰性能") {
		t.Fatal("普通机器商品不应识别")
	}
	if w.isAgentTierProduct(&migrate.Product{Type: "other", Name: "实名认证服务"}, "增值服务") {
		t.Fatal("other 但名称不含关键字不应识别")
	}
	w.opt.MapAgentTiers = false
	if w.isAgentTierProduct(&migrate.Product{Type: "other", Name: "银牌代理"}, "预存代理") {
		t.Fatal("口径关闭时不识别")
	}
}

// planIDs 把计划压成「来源表:id>上级」便于比对：f=一级分组表，g=商品分组表。
func planIDs(steps []categoryStep) []string {
	tag := func(c *migrate.Category) string {
		if c.First {
			return fmt.Sprintf("f%d", c.SrcID)
		}
		return fmt.Sprintf("g%d", c.SrcID)
	}
	out := make([]string, 0, len(steps))
	for _, st := range steps {
		s := tag(st.cat)
		if st.parent != nil {
			s += ">" + tag(st.parent)
		}
		out = append(out, s)
	}
	return out
}

func TestPlanCategories_Mofang3(t *testing.T) {
	// 魔方3：一级分组 1、2（2 下面没有商品分组），商品分组 1 无上级、2 挂一级分组 1、3 挂不存在的一级分组
	cats := []*migrate.Category{
		{SrcID: 1, First: true, Name: "大陆 | 云服务器"},
		{SrcID: 2, First: true, Name: "海外 | 云服务器"},
		{SrcID: 1, Name: "云服务器", ParentIsFirst: true},
		{SrcID: 2, Name: "十堰", ParentSrcID: 1, ParentIsFirst: true},
		{SrcID: 3, Name: "孤儿", ParentSrcID: 9, ParentIsFirst: true},
	}
	none := func(*migrate.Category) bool { return false }
	got := fmt.Sprint(planIDs(planCategories(cats, none)))
	// 商品分组 2 挂的是一级分组 1（不是同编号的商品分组 1）；没有子分组的一级分组 2 不建
	if want := "[f1 g1 g3 g2>f1]"; got != want {
		t.Fatalf("fresh plan = %s, want %s", got, want)
	}

	// 已迁移过的商品分组不改挂：一级分组 1 只服务于它，就不再建（建了也是空分组）
	g2Linked := func(c *migrate.Category) bool { return !c.First && c.SrcID == 2 }
	if got, want := fmt.Sprint(planIDs(planCategories(cats, g2Linked))), "[g1 g3 g2>f1]"; got != want {
		t.Fatalf("re-run plan = %s, want %s", got, want)
	}
	// 一级分组自己登记过的照常命中
	f1Linked := func(c *migrate.Category) bool { return c.First && c.SrcID == 1 }
	if got, want := fmt.Sprint(planIDs(planCategories(cats, f1Linked))), "[f1 g1 g3 g2>f1]"; got != want {
		t.Fatalf("f1 linked plan = %s, want %s", got, want)
	}
}

func TestPlanCategories_SameTableAtMostTwoLevels(t *testing.T) {
	// V10：同表 parent_id；万一来源有三级，第三级挂到最顶上那一级
	cats := []*migrate.Category{
		{SrcID: 3, Name: "C", ParentSrcID: 2},
		{SrcID: 1, Name: "A"},
		{SrcID: 2, Name: "B", ParentSrcID: 1},
		{SrcID: 4, Name: "D", ParentSrcID: 5}, // 上级不存在 → 一级
	}
	got := fmt.Sprint(planIDs(planCategories(cats, func(*migrate.Category) bool { return false })))
	if want := "[g1 g4 g3>g1 g2>g1]"; got != want {
		t.Fatalf("plan = %s, want %s", got, want)
	}
	if categoryLinkTable(&migrate.Category{First: true}) == categoryLinkTable(&migrate.Category{}) {
		t.Fatal("一级分组与商品分组必须分开登记")
	}
}

// ---- 魔方迁来的实例 + 到期处理（#116 黑龙云 ID66 复现改写，原 repro/ar116_repro_test.go）----
//
// 需要真实数据库（APP_DATABASE_URL），连不上就跳过。来源系统名随机（同 catFx），迁移登记互不干扰，结束按登记删掉。
// 迁移以后把实例的开通渠道换成进程内假渠道 migRenewFake（只计数，不连任何上游），再跑一轮真实的到期处理。

const migRenewFakeName = "fix2621migfake"

type migRenewFake struct{}

var migRenewFakeCalls sync.Map // "verb:externalID" -> int

func migRenewFakeHit(verb, ext string) {
	for {
		v, loaded := migRenewFakeCalls.LoadOrStore(verb+":"+ext, 1)
		if !loaded {
			return
		}
		if migRenewFakeCalls.CompareAndSwap(verb+":"+ext, v, v.(int)+1) {
			return
		}
	}
}

func migRenewFakeCount(verb, ext string) int {
	v, _ := migRenewFakeCalls.Load(verb + ":" + ext)
	n, _ := v.(int)
	return n
}

func (*migRenewFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: migRenewFakeName, Type: plugin.TypeProvisioner, Title: "测试迁移渠道", Version: "0"}
}
func (*migRenewFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, fmt.Errorf("not used")
}
func (*migRenewFake) Suspend(_ context.Context, ref plugin.ResourceRef, _ string) error {
	migRenewFakeHit("suspend", ref.ExternalID)
	return nil
}
func (*migRenewFake) Unsuspend(_ context.Context, ref plugin.ResourceRef) error {
	migRenewFakeHit("unsuspend", ref.ExternalID)
	return nil
}
func (*migRenewFake) Terminate(_ context.Context, ref plugin.ResourceRef, _ string) error {
	migRenewFakeHit("terminate", ref.ExternalID)
	return nil
}
func (*migRenewFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*migRenewFake) Renew(_ context.Context, ref plugin.ResourceRef, _ string, _ int) error {
	migRenewFakeHit("renew", ref.ExternalID)
	return nil
}
func (*migRenewFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&migRenewFake{}) }

// migHost 一台来源主机：客户（余额）+ 实例。
type migHost struct {
	key       string
	amount    string // shd_host.amount → current_price
	autoRenew bool
	due       time.Duration // 到期 = 迁移时刻 + due
	balance   string        // 迁移后客户的可用余额
}

type migRenewFx struct {
	t    *testing.T
	ctx  context.Context
	sys  migrate.System
	si   map[string]int64
	acct map[string]int64
	due  map[string]time.Time
	ext  map[string]string
}

// newMigRenewFx 迁一个商品（月付商品价 48）+ 每台主机一个客户，再把实例换到假渠道、余额设好。
func newMigRenewFx(t *testing.T, hosts []migHost) *migRenewFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(ctx, migRenewFakeName, true); err != nil {
		t.Fatal(err)
	}
	fx := &migRenewFx{t: t, ctx: ctx, sys: migrate.System(fmt.Sprintf("t%d", time.Now().UnixNano()%1e9)),
		si: map[string]int64{}, acct: map[string]int64{}, due: map[string]time.Time{}, ext: map[string]string{}}
	t.Cleanup(fx.cleanup)
	now := time.Now()
	ds := &migrate.Dataset{System: fx.sys, Version: "test",
		Categories: []*migrate.Category{{SrcID: 1, Name: "云服务器"}},
		Products: []*migrate.Product{{SrcID: 67, CategorySrcID: 1, Name: "云服务器 月付48", PayType: "recurring",
			Prices: []migrate.Price{{Cycle: "monthly", Price: "48.00"}}}},
	}
	for i, h := range hosts {
		src := int64(1001 + i)
		due := time.Unix(now.Add(h.due).Unix(), 0)
		fx.due[h.key] = due
		ds.Clients = append(ds.Clients, &migrate.Client{SrcID: src, Username: fmt.Sprintf("mig2621_%s_%s", fx.sys, h.key), Status: 1})
		ds.Hosts = append(ds.Hosts, &migrate.Host{SrcID: src, ClientSrcID: src, ProductSrcID: 67, Name: "ser" + h.key,
			Status: migrate.HostActive, BillingCycle: "monthly", RenewAmount: h.amount, AutoRenew: h.autoRenew,
			CreatedAt: now.Add(-60 * 24 * time.Hour).Unix(), DueAt: due.Unix()})
	}
	rep, err := Run(ctx, ds, Options{ImportProducts: true, Currency: "CNY", SourceLabel: "测试来源", JobID: 900000116})
	if err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	for _, is := range rep.Issues {
		if is.Level == "error" {
			t.Fatalf("迁移有错误: %+v", is)
		}
	}
	for i, h := range hosts {
		src := int64(1001 + i)
		fx.si[h.key] = fx.link("host", src)
		tenant := fx.link("client", src)
		if err := globals.DB.Pool.QueryRow(ctx, `UPDATE asset_accounts SET balance = $2 WHERE tenant_id = $1 AND type = 'cash' RETURNING id`,
			tenant, h.balance).Scan(new(int64)); err != nil {
			t.Fatalf("设余额: %v", err)
		}
		var acct int64
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT id FROM asset_accounts WHERE tenant_id = $1 AND type = 'cash'`, tenant).Scan(&acct)
		fx.acct[h.key] = acct
		fx.ext[h.key] = fmt.Sprintf("mig2621-%s-%s", fx.sys, h.key)
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE service_instance_hosts SET provisioner = $2, endpoint_id = 0, external_id = $3, provision_status = 'active'
			WHERE service_instance_id = $1`, fx.si[h.key], migRenewFakeName, fx.ext[h.key]); err != nil {
			t.Fatal(err)
		}
	}
	return fx
}

func (fx *migRenewFx) link(table string, src int64) int64 {
	fx.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT target_id FROM migration_links WHERE source_system = $1 AND source_table = $2 AND source_id = $3`,
		string(fx.sys), table, src).Scan(&id); err != nil {
		fx.t.Fatalf("找不到 %s %d 的迁移登记: %v", table, src, err)
	}
	return id
}

func (fx *migRenewFx) cleanup() {
	ctx, pool := fx.ctx, globals.DB.Pool
	_ = globals.PluginManager.SetEnabled(ctx, migRenewFakeName, false)
	links := `SELECT target_id FROM migration_links WHERE source_system = $1 AND target_table = `
	for _, q := range []string{
		`DELETE FROM provision_tasks WHERE service_instance_id IN (` + links + `'service_instances')`,
		`DELETE FROM service_instance_hosts WHERE service_instance_id IN (` + links + `'service_instances')`,
		`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id IN (` + links + `'tenants'))`,
		`DELETE FROM transaction_records WHERE tenant_id IN (` + links + `'tenants')`,
		`DELETE FROM tenant_messages WHERE tenant_id IN (` + links + `'tenants')`,
		`DELETE FROM notification_logs WHERE tenant_id IN (` + links + `'tenants')`,
		`DELETE FROM service_instances WHERE id IN (` + links + `'service_instances')`,
		`DELETE FROM asset_accounts WHERE tenant_id IN (` + links + `'tenants')`,
		`WITH t AS (DELETE FROM tenants WHERE id IN (` + links + `'tenants') RETURNING user_id) DELETE FROM users WHERE id IN (SELECT user_id FROM t)`,
		`DELETE FROM pricing_plans WHERE product_id IN (` + links + `'products')`,
		`DELETE FROM products WHERE id IN (` + links + `'products')`,
		`DELETE FROM product_categories WHERE code LIKE 'mig-' || $1 || '-%'`,
		`DELETE FROM migration_links WHERE source_system = $1`,
	} {
		if _, err := pool.Exec(ctx, q, string(fx.sys)); err != nil {
			fx.t.Logf("清理失败（忽略）%s: %v", q, err)
		}
	}
}

type migRow struct {
	status  int16
	billing string
	expires time.Time
	balance string
}

func (fx *migRenewFx) row(key string) migRow {
	fx.t.Helper()
	var r migRow
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT si.status, COALESCE(si.billing_status, ''), si.expires_at,
		(SELECT balance::numeric(20,2)::text FROM asset_accounts WHERE id = $2)
		FROM service_instances si WHERE si.id = $1`, fx.si[key], fx.acct[key]).Scan(&r.status, &r.billing, &r.expires, &r.balance); err != nil {
		fx.t.Fatalf("读实例 %s: %v", key, err)
	}
	return r
}

func (fx *migRenewFx) runCycleCheck() {
	fx.t.Helper()
	if err := billing_engine.RunJob(fx.ctx, "billing_cycle_check", 0); err != nil {
		fx.t.Fatalf("跑到期处理: %v", err)
	}
}

// 验收 5（#116 R6）：迁移来的服务按魔方里的原价（shd_host.amount → 实例现价）续费，不按商品价。
// 迁移建的计价方案不再把续费价写成商品价（留空），续费退回实例现价。
func TestMigratedAutoRenewUsesInstancePrice(t *testing.T) {
	fx := newMigRenewFx(t, []migHost{
		{key: "C", amount: "58.00", autoRenew: true, due: time.Hour, balance: "100"}, // 现价 58、商品价 48 → 按 58 扣
		{key: "D", amount: "40.00", autoRenew: true, due: time.Hour, balance: "45"},  // 现价 40、余额 45 → 能续上
	})
	var renewal *string
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT renewal_price::text FROM pricing_plans WHERE product_id = $1`, fx.link("product", 67)).Scan(&renewal); err != nil {
		t.Fatal(err)
	}
	if renewal != nil {
		t.Errorf("迁移建的计价方案续费价应留空（续费退回实例现价），得到 %s", *renewal)
	}

	fx.runCycleCheck()
	for _, c := range []struct{ key, balance string }{{"C", "42.00"}, {"D", "5.00"}} {
		r := fx.row(c.key)
		if want := fx.due[c.key].AddDate(0, 1, 0); !r.expires.Equal(want) || r.billing != "normal" || r.balance != c.balance {
			t.Errorf("%s 应按实例现价续上（余额剩 %s）：expires=%s（想要 %s）billing=%s 余额 %s", c.key, c.balance,
				r.expires.Local().Format(time.DateTime), want.Format(time.DateTime), r.billing, r.balance)
		}
		if n := migRenewFakeCount("renew", fx.ext[c.key]); n != 1 {
			t.Errorf("%s 续上以后应同步上游续费 1 次，得到 %d 次", c.key, n)
		}
	}
}

// 验收 5 的升级迁移（#116 R6）：已经迁完的站，迁移建的方案（extra.source 是 mofang3 / zjmf10）里续费价等于商品价的，
// 升级时清空；站长改过的（不等于商品价）不动；别的来源不动。只跑一次：之后站长自己再设成和商品价一样，也不再清。
func TestFixupClearsMigratedRenewalPrice(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx, pool := context.Background(), globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	var cat, crt, pid int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code) VALUES ('fix2621', $1) RETURNING id`, "fix2621-cat-"+sfx).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'fix2621', 'manual') RETURNING id`, "fix2621-crt-"+sfx).Scan(&crt); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'fix2621', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, crt, "fix2621-p-"+sfx).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
	})
	plan := func(cycle, base, renewal, source string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, renewal_price, currency, priority, status, extra)
			VALUES ($1, $2, 'prepaid', $2, $3, $4, 'CNY', 0, 1, jsonb_build_object('source', $5::text)) RETURNING id`, pid, cycle, base, renewal, source).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	m3 := plan("monthly", "48", "48", "mofang3")          // 迁移写的：清
	v10 := plan("quarterly", "140", "140", "zjmf10")      // 迁移写的：清
	edited := plan("annually", "500", "450", "mofang3")   // 站长改过：不动
	other := plan("semi_annually", "260", "260", "admin") // 不是迁移建的：不动

	const marker = "data_2621_migrated_renewal_price"
	if _, err := pool.Exec(ctx, `DELETE FROM migrations WHERE version = $1`, marker); err != nil {
		t.Fatal(err)
	}
	if err := globals.RunLegacyFixups(ctx, pool); err != nil {
		t.Fatalf("升级迁移失败: %v", err)
	}
	renewalOf := func(id int64) string {
		var s *string
		_ = pool.QueryRow(ctx, `SELECT renewal_price::text FROM pricing_plans WHERE id = $1`, id).Scan(&s)
		if s == nil {
			return "NULL"
		}
		return *s
	}
	for _, c := range []struct {
		name string
		id   int64
		want string
	}{{"魔方3 迁移写的", m3, "NULL"}, {"V10 迁移写的", v10, "NULL"}, {"站长改过的", edited, "450.00"}, {"非迁移方案", other, "260.00"}} {
		if got := renewalOf(c.id); got != c.want {
			t.Errorf("%s：续费价应为 %s，得到 %s", c.name, c.want, got)
		}
	}
	// 只跑一次：站长之后自己把续费价设成和商品价一样，再启动也不清
	if _, err := pool.Exec(ctx, `UPDATE pricing_plans SET renewal_price = base_price WHERE id = $1`, m3); err != nil {
		t.Fatal(err)
	}
	if err := globals.RunLegacyFixups(ctx, pool); err != nil {
		t.Fatalf("第二次升级迁移失败: %v", err)
	}
	if got := renewalOf(m3); got != "48.00" {
		t.Errorf("升级迁移只跑一次，之后站长设的续费价不该再被清，得到 %s", got)
	}
}

// 验收 6（#116 R7）+ 验收 9 / 11（#116 R10）：魔方里是 Active、迁移时已经过了到期时间 30 天的，落成运行中，交给到期处理。
// 第一次被到期处理碰到时不管开没开自动续费都按「没开」走（R10，主人 12-15 定：上游可能早删了，扣了钱续不上只能人工退款）：
// 置过期、停机、标过期时间 = 这一刻；不扣钱、不去上游续费。保留期（从标过期那一刻算）内不回收，过了才回收。
// 客户 / 管理员手动续上以后就和普通实例一样：下一个到期前 23 小时照常自动续、扣续费价。迁移时没过期的不受影响。
func TestMigratedAlreadyExpiredGoesThroughExpiry(t *testing.T) {
	var prev *string
	fx := newMigRenewFx(t, []migHost{
		{key: "G", amount: "48.00", autoRenew: true, due: -30 * 24 * time.Hour, balance: "100"},
		{key: "H", amount: "48.00", autoRenew: false, due: -30 * 24 * time.Hour, balance: "0"},
		{key: "K", amount: "48.00", autoRenew: true, due: 23 * time.Hour, balance: "100"}, // 迁移时没过期
	})
	ctx, pool := fx.ctx, globals.DB.Pool
	_ = pool.QueryRow(ctx, `SELECT value FROM config WHERE key = 'billing.retain_days'`).Scan(&prev)
	if _, err := pool.Exec(ctx, `INSERT INTO config (key, value, description, title, user_visible, type) VALUES ('billing.retain_days', '7', 'fix2621', 'fix2621', false, 'number')
		ON CONFLICT (key) DO UPDATE SET value = '7'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if prev != nil {
			_, _ = pool.Exec(context.Background(), `UPDATE config SET value = $1 WHERE key = 'billing.retain_days'`, *prev)
		} else {
			_, _ = pool.Exec(context.Background(), `DELETE FROM config WHERE key = 'billing.retain_days'`)
		}
	})
	for _, k := range []string{"G", "H"} {
		if r := fx.row(k); r.status != 1 {
			t.Fatalf("%s 魔方里是 Active、迁移时已过期：应落成运行中（1）交给到期处理，得到 status=%d", k, r.status)
		}
	}
	expiredSince := func(key string) time.Time {
		var ts time.Time
		_ = pool.QueryRow(ctx, `SELECT (extra->>'expired_since')::timestamptz FROM service_instances WHERE id = $1`, fx.si[key]).Scan(&ts)
		return ts
	}

	start := time.Now().Add(-time.Second)
	fx.runCycleCheck()
	g := fx.row("G")
	if since := expiredSince("G"); g.status != 3 || since.Before(start) || since.After(time.Now()) {
		t.Errorf("G 迁移时已过期、开着自动续费：第一次到期处理应置过期、标过期时间 = 这一刻，得到 status=%d expired_since=%s",
			g.status, since.Local().Format(time.DateTime))
	}
	if g.balance != "100.00" || migRenewFakeCount("renew", fx.ext["G"]) != 0 || migRenewFakeCount("suspend", fx.ext["G"]) != 1 {
		t.Errorf("G 第一次不自动扣：余额不变、上游续费 0 次、停机 1 次，得到余额 %s 上游续费 %d 次 停机 %d 次",
			g.balance, migRenewFakeCount("renew", fx.ext["G"]), migRenewFakeCount("suspend", fx.ext["G"]))
	}
	if k := fx.row("K"); !k.expires.Equal(fx.due["K"].AddDate(0, 1, 0)) || k.balance != "52.00" || migRenewFakeCount("renew", fx.ext["K"]) != 1 {
		t.Errorf("K 迁移时没过期：到期前 23 小时照常自动续（扣 48、上游续费 1 次），得到 expires=%s 余额 %s 上游续费 %d 次",
			k.expires.Local().Format(time.DateTime), k.balance, migRenewFakeCount("renew", fx.ext["K"]))
	}
	if h := fx.row("H"); h.status != 3 || migRenewFakeCount("suspend", fx.ext["H"]) != 1 {
		t.Errorf("H 没开自动续费：应置过期并停机，得到 status=%d 停机 %d 次", h.status, migRenewFakeCount("suspend", fx.ext["H"]))
	}
	fx.runCycleCheck()
	if g := fx.row("G"); g.status != 3 || g.balance != "100.00" || migRenewFakeCount("terminate", fx.ext["G"]) != 0 {
		t.Errorf("G 刚标过期：保留期内不回收、也不再去扣，得到 status=%d 余额 %s 上游退订 %d 次", g.status, g.balance, migRenewFakeCount("terminate", fx.ext["G"]))
	}

	// 管理员后台给 G 手动续上（过期 30 天的月付，从旧到期日接着算，续 2 期才到未来）：之后就是普通实例
	periods := int32(2)
	if _, rc := service_instance_service.Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{
		Id: fx.si["G"], Periods: &periods}); rc != code.Success {
		t.Fatalf("管理员手动续费 G: %d", rc)
	}
	if g := fx.row("G"); g.status != 1 || !g.expires.Equal(fx.due["G"].AddDate(0, 2, 0)) {
		t.Fatalf("G 手动续上 2 期：应回到运行中、到期 %s，得到 status=%d expires=%s", fx.due["G"].AddDate(0, 2, 0).Format(time.DateTime),
			g.status, g.expires.Local().Format(time.DateTime))
	}
	renewsBefore := migRenewFakeCount("renew", fx.ext["G"])
	fx.runCycleCheck()
	if g := fx.row("G"); g.status != 1 || g.balance != "100.00" {
		t.Errorf("G 续上以后离到期还远：不该动，得到 status=%d 余额 %s", g.status, g.balance)
	}
	// 到了下一个到期前 23 小时：照常自动续、扣续费价（续费价留空 → 实例现价 48）
	nextDue := time.Now().Add(23 * time.Hour).Truncate(time.Second)
	if _, err := pool.Exec(ctx, `UPDATE service_instances SET expires_at = $2, next_billing_at = $2, current_cycle_end = $2 WHERE id = $1`, fx.si["G"], nextDue); err != nil {
		t.Fatal(err)
	}
	fx.runCycleCheck()
	if g := fx.row("G"); !g.expires.Equal(nextDue.AddDate(0, 1, 0)) || g.balance != "52.00" || migRenewFakeCount("renew", fx.ext["G"]) != renewsBefore+1 {
		t.Errorf("G 手动续上以后，下一个到期前 23 小时应照常自动续（扣 48、上游续费 1 次），得到 expires=%s 余额 %s 上游续费 %d 次",
			g.expires.Local().Format(time.DateTime), g.balance, migRenewFakeCount("renew", fx.ext["G"])-renewsBefore)
	}

	fx.runCycleCheck()
	if h := fx.row("H"); h.status != 3 || migRenewFakeCount("terminate", fx.ext["H"]) != 0 {
		t.Errorf("H 刚标过期（到期已 30 天）：保留期内不该回收，得到 status=%d 上游退订 %d 次", h.status, migRenewFakeCount("terminate", fx.ext["H"]))
	}
	if _, err := pool.Exec(ctx, `UPDATE service_instances SET extra = jsonb_set(extra, '{expired_since}', to_jsonb(NOW() - interval '8 days')) WHERE id = $1`, fx.si["H"]); err != nil {
		t.Fatal(err)
	}
	fx.runCycleCheck()
	if h := fx.row("H"); h.status != 4 || migRenewFakeCount("terminate", fx.ext["H"]) != 1 {
		t.Errorf("H 标过期 8 天、过了保留期：应回收并去上游退订，得到 status=%d 上游退订 %d 次", h.status, migRenewFakeCount("terminate", fx.ext["H"]))
	}
}

// 验收 10（#116 R11）：迁移写进库的周期用本平台的规范写法。魔方的半年付 semiannually 写成 semi_annually
// （实例、计价方案、商品的周期列表都是）；按天付 daily 本平台没有别名，原样。配置项按周期的加价照样挂到半年付方案上。
func TestMigrationStoresCanonicalCycles(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx, pool := context.Background(), globals.DB.Pool
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err) // fx.cleanup 要用
	}
	fx := &migRenewFx{t: t, ctx: ctx, sys: migrate.System(fmt.Sprintf("c%d", time.Now().UnixNano()%1e9)),
		si: map[string]int64{}, acct: map[string]int64{}, due: map[string]time.Time{}, ext: map[string]string{}}
	t.Cleanup(fx.cleanup)
	t.Cleanup(func() {
		pid := `(SELECT target_id FROM migration_links WHERE source_system = $1 AND target_table = 'products')`
		for _, q := range []string{
			`DELETE FROM pricing_tiers WHERE pricing_item_id IN (SELECT id FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id IN ` + pid + `))`,
			`DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id IN ` + pid + `)`,
			`DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id IN ` + pid + `)`,
			`DELETE FROM spec_templates WHERE product_id IN ` + pid,
		} {
			_, _ = pool.Exec(ctx, q, string(fx.sys))
		}
	})
	now := time.Now()
	prices := func(m, s, d string) []migrate.Price {
		return []migrate.Price{{Cycle: "monthly", Price: m}, {Cycle: "semiannually", Price: s}, {Cycle: "daily", Price: d}}
	}
	ds := &migrate.Dataset{System: fx.sys, Version: "test",
		Categories: []*migrate.Category{{SrcID: 1, Name: "云服务器"}},
		Products: []*migrate.Product{{SrcID: 68, CategorySrcID: 1, Name: "云服务器 多周期", PayType: "recurring",
			Prices: prices("10.00", "50.00", "1.00"),
			ConfigOptions: []migrate.ConfigOption{{SrcID: 1, Name: "bw|带宽", Type: "dropdown", Options: []migrate.ConfigSubOption{
				{SrcID: 11, Name: "10|10Mbps", Prices: prices("0", "0", "0")},
				{SrcID: 12, Name: "20|20Mbps", Prices: prices("10", "55", "1")},
			}}}}},
	}
	for i, cyc := range []string{"semiannually", "daily"} {
		src := int64(2001 + i)
		ds.Clients = append(ds.Clients, &migrate.Client{SrcID: src, Username: fmt.Sprintf("mig2621c_%s_%d", fx.sys, i), Status: 1})
		ds.Hosts = append(ds.Hosts, &migrate.Host{SrcID: src, ClientSrcID: src, ProductSrcID: 68, Name: "ser-" + cyc,
			Status: migrate.HostActive, BillingCycle: cyc, RenewAmount: "50.00",
			CreatedAt: now.Add(-60 * 24 * time.Hour).Unix(), DueAt: now.Add(30 * 24 * time.Hour).Unix()})
	}
	rep, err := Run(ctx, ds, Options{ImportProducts: true, Currency: "CNY", SourceLabel: "测试来源", JobID: 900000117})
	if err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	for _, is := range rep.Issues {
		if is.Level == "error" {
			t.Fatalf("迁移有错误: %+v", is)
		}
	}
	pid := fx.link("product", 68)
	for src, want := range map[int64]string{2001: "semi_annually", 2002: "daily"} {
		var got string
		_ = pool.QueryRow(ctx, `SELECT billing_cycle FROM service_instances WHERE id = $1`, fx.link("host", src)).Scan(&got)
		if got != want {
			t.Errorf("实例 %d 的周期应存成 %s，得到 %s", src, want, got)
		}
	}
	var cycles string
	_ = pool.QueryRow(ctx, `SELECT billing_cycles::text FROM products WHERE id = $1`, pid).Scan(&cycles)
	if cycles != `["monthly", "semi_annually", "daily"]` {
		t.Errorf("商品的周期列表应是规范写法，得到 %s", cycles)
	}
	plans := map[string]string{}
	rows, err := pool.Query(ctx, `SELECT billing_cycle, name FROM pricing_plans WHERE product_id = $1`, pid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c, n string
		_ = rows.Scan(&c, &n)
		plans[c] = n
	}
	rows.Close()
	if len(plans) != 3 || plans["semi_annually"] != "半年付" || plans["daily"] != "天" || plans["monthly"] != "月付" {
		t.Errorf("计价方案的周期应是 monthly / semi_annually / daily（名称照旧），得到 %v", plans)
	}
	var flat string
	_ = pool.QueryRow(ctx, `SELECT COALESCE(MAX(t.flat_fee)::numeric(20,2)::text, '') FROM pricing_tiers t
		JOIN pricing_items i ON i.id = t.pricing_item_id JOIN pricing_plans p ON p.id = i.plan_id
		WHERE p.product_id = $1 AND p.billing_cycle = 'semi_annually' AND i.spec_code = 'bw'`, pid).Scan(&flat)
	if flat != "55.00" {
		t.Errorf("带宽的半年付加价应挂到 semi_annually 方案上（55），得到 %q", flat)
	}
}

// 验收 10 的升级迁移（#116 R11）：已经迁完的站，库里的 semiannually 改成 semi_annually——实例、计价方案、商品的周期列表；
// daily 不动；商品开通参数里给老财务上游的 billingcycle 不动。WHERE 天然幂等，再跑一次不变。
func TestFixupNormalizesSemiannually(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx, pool := context.Background(), globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	cat := id(`INSERT INTO product_categories (name, code) VALUES ('fix2621', $1) RETURNING id`, "fix2621-cyc-cat-"+sfx)
	crt := id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'fix2621', 'manual') RETURNING id`, "fix2621-cyc-crt-"+sfx)
	product := func(code, cycles string) int64 {
		return id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles, status, provision_params)
			VALUES ($1, $2, 'fix2621', $3, '["prepaid"]'::jsonb, $4::jsonb, 1, '{"billingcycle": "semiannually"}'::jsonb) RETURNING id`,
			cat, crt, code+sfx, cycles)
	}
	p1 := product("fix2621-cyc-a-", `["monthly", "semiannually", "daily"]`)
	p2 := product("fix2621-cyc-b-", `["semiannually", "semi_annually"]`)
	p3 := product("fix2621-cyc-c-", `["monthly"]`)
	plan := func(pid int64, cycle string) int64 {
		return id(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status, extra)
			VALUES ($1, $2, 'prepaid', $2, 10, 'CNY', 0, 1, '{"source": "mofang3"}'::jsonb) RETURNING id`, pid, cycle)
	}
	planS, planD := plan(p1, "semiannually"), plan(p1, "daily")
	uid := id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "fix2621-cyc-u-"+sfx)
	tenant := id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'fix2621') RETURNING id`, uid)
	inst := func(cycle string) int64 {
		return id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price, expires_at, extra)
			VALUES ($1, $2, 'fix2621', '{}'::jsonb, 1, 'prepaid', $3, 10, NOW() + interval '10 days', '{"source": "mofang3"}'::jsonb) RETURNING id`, tenant, p1, cycle)
	}
	siS, siD := inst("semiannually"), inst("daily")
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id IN ($1, $2, $3)`, p1, p2, p3)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id IN ($1, $2, $3)`, p1, p2, p3)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
	})

	type snap struct{ siS, siD, planS, planD, p1, p2, p3, params, upd string }
	read := func() snap {
		var s snap
		q := func(dst *string, sql string, args ...any) {
			if err := pool.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		q(&s.siS, `SELECT billing_cycle FROM service_instances WHERE id = $1`, siS)
		q(&s.siD, `SELECT billing_cycle FROM service_instances WHERE id = $1`, siD)
		q(&s.planS, `SELECT billing_cycle FROM pricing_plans WHERE id = $1`, planS)
		q(&s.planD, `SELECT billing_cycle FROM pricing_plans WHERE id = $1`, planD)
		q(&s.p1, `SELECT billing_cycles::text FROM products WHERE id = $1`, p1)
		q(&s.p2, `SELECT billing_cycles::text FROM products WHERE id = $1`, p2)
		q(&s.p3, `SELECT billing_cycles::text FROM products WHERE id = $1`, p3)
		q(&s.params, `SELECT provision_params->>'billingcycle' FROM products WHERE id = $1`, p1)
		q(&s.upd, `SELECT updated_at::text FROM service_instances WHERE id = $1`, siS)
		return s
	}
	if err := globals.RunLegacyFixups(ctx, pool); err != nil {
		t.Fatalf("升级迁移失败: %v", err)
	}
	got := read()
	want := snap{siS: "semi_annually", siD: "daily", planS: "semi_annually", planD: "daily",
		p1: `["monthly", "semi_annually", "daily"]`, p2: `["semi_annually"]`, p3: `["monthly"]`, params: "semiannually", upd: got.upd}
	if got != want {
		t.Errorf("升级迁移后：\n得到 %+v\n想要 %+v", got, want)
	}
	if err := globals.RunLegacyFixups(ctx, pool); err != nil {
		t.Fatalf("第二次升级迁移失败: %v", err)
	}
	if again := read(); again != got {
		t.Errorf("升级迁移再跑一次应不变：\n第一次 %+v\n第二次 %+v", got, again)
	}
}
