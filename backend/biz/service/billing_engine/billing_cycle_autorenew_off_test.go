package billing_engine

// 到期处理这一轮开始以后客户关掉了自动续费，「已到期」那一支不能再扣一期（2.6.3.1 E3b）。
//
// 2.6.2.1 堵了提前 24 小时那一支（逐台重读的 WHERE 带 auto_renew），已到期那一支没堵：
//   - 逐台重读不取 auto_renew，扣费还按这一轮开头读到的「开着」走；
//   - 扣费那句 UPDATE 对已到期的不看 auto_renew（`expires_at <= now OR auto_renew`）。
// 一轮最长要跑好几分钟（排在前面的转售机器每台都要当场去上游续费同步），客户这段时间里关掉自动续费，
// 照样被扣一期。现在重读带出 auto_renew、扣费 UPDATE 无条件要求 auto_renew，关掉了就按没开处理（到期置过期）。
//
// 两条测试：
//   - 关在逐台重读之前：用 billing_cycle_concurrent_renew_test.go 的假转售渠道，排在前面那台当场续上游时关掉后面那台的；
//   - 关在重读之后、扣费写库之前：用一个不提交的事务先占住这一行（里面把自动续费关了），扣费的写库排在它后面。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

type autoRenewOffFixture struct {
	t      *testing.T
	ctx    context.Context
	sfx    string
	tenant int64
	acct   int64
	pid    int64
}

func newAutoRenewOffFixture(t *testing.T) *autoRenewOffFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(ctx, cycleRaceName, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), cycleRaceName, false) })
	f := &autoRenewOffFixture{t: t, ctx: ctx, sfx: fmt.Sprintf("%d", time.Now().UnixNano())}
	uid := f.one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "e3b-u-"+f.sfx)
	f.tenant = f.one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'e3b') RETURNING id`, uid)
	f.acct = f.one(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'cash', 'CNY', 'e3b cash', 1000, 0, 1000, 0, 0, 1, 1) RETURNING id`, f.tenant)
	cat := f.one(`INSERT INTO product_categories (name, code) VALUES ('e3b', $1) RETURNING id`, "e3b-cat-"+f.sfx)
	crt := f.one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'e3b', $2) RETURNING id`, "e3b-crt-"+f.sfx, cycleRaceName)
	f.pid = f.one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'e3b', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "e3b-p-"+f.sfx)
	t.Cleanup(func() {
		ctx := context.Background()
		tenant := f.tenant
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_transactions WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_accounts WHERE id = $1`, f.acct)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, f.pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	return f
}

func (f *autoRenewOffFixture) one(sql string, args ...any) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// inst 一台开着自动续费、一小时前到期的预付费机器，挂在假转售渠道上；返回实例 id 和上游机器号。
func (f *autoRenewOffFixture) inst(name string, price int, expired time.Time) (int64, string) {
	f.t.Helper()
	id := f.one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
	                   billing_status, current_price, auto_renew, expires_at, extra)
		VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'monthly', 'normal', $4, true, $5, '{}'::jsonb) RETURNING id`,
		f.tenant, f.pid, name, price, expired)
	ext := "e3b-" + name + "-" + f.sfx
	if _, err := globals.DB.Pool.Exec(f.ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, 0, $3, 'active')`, id, cycleRaceName, ext); err != nil {
		f.t.Fatal(err)
	}
	return id, ext
}

// state 实例的状态、到期日、自动续费扣了几笔、账户余额。
func (f *autoRenewOffFixture) state(id int64) (st int16, exp time.Time, charges int, balance string) {
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT status, expires_at FROM service_instances WHERE id = $1`, id).Scan(&st, &exp)
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM asset_transactions WHERE related_type = 'renewal' AND related_id = $1`, id).Scan(&charges)
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT balance::numeric::text FROM asset_accounts WHERE id = $1`, f.acct).Scan(&balance)
	return
}

var autoRenewOffCfg = &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}

// 这一轮开头读到「开着」，逐台重读之前客户关掉了：不扣费，按没开处理（到期置过期）。
func TestCycleCheckHonorsAutoRenewTurnedOffBeforeReload(t *testing.T) {
	f := newAutoRenewOffFixture(t)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	_, extA := f.inst("A", 0, expired) // 排在前面：自动续费成功后当场去上游续费同步
	siB, _ := f.inst("B", 10, expired) // 排在后面，每期 10 元

	// A 的上游续费同步进行中，客户把 B 的自动续费关了
	turnedOff := false
	cycleRaceHook = func(ext string) {
		if ext == extA && !turnedOff {
			turnedOff = repo.NewServiceInstanceRepo().SetAutoRenew(f.ctx, siB, f.tenant, false)
		}
	}
	defer func() { cycleRaceHook = nil }()

	runBillingCycleCheck(f.ctx, autoRenewOffCfg)
	if !turnedOff {
		t.Fatal("前置不成立：没在这一轮进行中关掉 B 的自动续费")
	}
	st, exp, charges, balance := f.state(siB)
	t.Logf("B：status=%d，到期 %s，自动续费扣款 %d 笔，余额 %s", st, exp.Local().Format("2006-01-02 15:04"), charges, balance)
	if charges != 0 || !exp.Equal(expired) {
		t.Fatalf("客户已经关掉自动续费，不应再扣一期、不应改到期：扣了 %d 笔，到期 %s", charges, exp.Local().Format("2006-01-02 15:04"))
	}
	if st != repo.ServiceInstanceStatusExpired {
		t.Fatalf("关掉自动续费、已经到期，应按没开处理置成已过期，实际 status=%d", st)
	}
}

// 逐台重读时还开着，扣费写库之前客户关掉了（那一句已经排在前面、先写进去）：扣费整笔回滚，不扣钱、不续期。
func TestCycleCheckHonorsAutoRenewTurnedOffBeforeCharge(t *testing.T) {
	f := newAutoRenewOffFixture(t)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	siB, _ := f.inst("B", 10, expired)

	// 客户关自动续费的那一句正在写、还没提交（它先拿到了这一行）
	tx, err := globals.DB.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var pid int32
	if err := tx.QueryRow(f.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.ctx, `UPDATE service_instances SET auto_renew = false, updated_at = NOW() WHERE id = $1`, siB); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() { runBillingCycleCheck(f.ctx, autoRenewOffCfg); close(done) }()
	waitBlockedBy(t, f.ctx, pid, done)
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	<-done

	st, exp, charges, balance := f.state(siB)
	t.Logf("B：status=%d，到期 %s，自动续费扣款 %d 笔，余额 %s", st, exp.Local().Format("2006-01-02 15:04"), charges, balance)
	var untouched bool
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT balance = 1000 FROM asset_accounts WHERE id = $1`, f.acct).Scan(&untouched)
	if charges != 0 || !untouched || !exp.Equal(expired) {
		t.Fatalf("扣费写库前客户已经关掉自动续费，这一笔应整笔回滚：扣了 %d 笔，余额 %s，到期 %s",
			charges, balance, exp.Local().Format("2006-01-02 15:04"))
	}
}

// waitBlockedBy 等到有语句排在这个事务后面（被它挡住）；done 先关了说明没有语句来改这一行，直接失败。
func waitBlockedBy(t *testing.T, ctx context.Context, pid int32, done <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatal("到期处理这一轮已经跑完，没有去改这一台（前置不成立）")
		default:
		}
		var n int
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, pid).Scan(&n)
		if n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等了 15 秒，到期处理还没排到这一台")
}
