package billing_engine

// 每天 00:05 的到期处理不再用开头读到的旧到期日覆盖写回（代码审查 2026-12-10 upgrade-02）。
//
// runBillingCycleCheck 开头一次读出最多 500 台到期实例（连带当时的到期日），再逐台处理；2.6 起每台自动续费成功的
// 转售机器还要当场去上游续费同步（最长 10 分钟），一轮可以拖很久。这段时间里客户给排在后面的机器付了续费单：
//   - 开了自动续费的：轮到它时照样再扣一期，到期日被写回「旧到期 + 1 期」，客户付两期钱只拿一期；
//   - 没开自动续费的：照样被置成「已过期」并去上游停机。
// 现在逐台处理前重读这一台（还在到期名单里才处理），写回时带上读到的到期日做条件更新，期间续过费的跳过。
//
// 用假的转售渠道模拟「排在前面那台正在当场续上游」：它被调用时，客户用真实的续费入口
// （repo.RenewServiceInstance，provisionRenew 用的那一句）给后面两台各续 1 个月。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const cycleRaceName = "lcfbecyclerace"

type cycleRaceFake struct{}

var (
	cycleRaceHook    func(ext string)
	cycleRaceSuspend = map[string]int{}
)

func (*cycleRaceFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: cycleRaceName, Type: plugin.TypeProvisioner, Title: "测试转售渠道", Version: "0"}
}
func (*cycleRaceFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, fmt.Errorf("not used")
}
func (*cycleRaceFake) Suspend(_ context.Context, ref plugin.ResourceRef, _ string) error {
	cycleRaceSuspend[ref.ExternalID]++
	return nil
}
func (*cycleRaceFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*cycleRaceFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*cycleRaceFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*cycleRaceFake) Renew(_ context.Context, ref plugin.ResourceRef, _ string, _ int) error {
	if cycleRaceHook != nil {
		cycleRaceHook(ref.ExternalID)
	}
	return nil
}
func (*cycleRaceFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&cycleRaceFake{}) }

func TestCycleCheckSkipsInstancesRenewedMeanwhile(t *testing.T) {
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
	defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), cycleRaceName, false) }()

	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfc-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfc') RETURNING id`, uid)
	acct := one(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'cash', 'CNY', 'lcfc cash', 1000, 0, 1000, 0, 0, 1, 1) RETURNING id`, tenant)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfc', $1) RETURNING id`, "lcfc-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfc', $2) RETURNING id`, "lcfc-crt-"+sfx, cycleRaceName)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfc', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfc-p-"+sfx)
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_transactions WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_accounts WHERE id = $1`, acct)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()

	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	inst := func(name string, price int, autoRenew bool) (int64, string) {
		t.Helper()
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, auto_renew, expires_at, extra)
			VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'monthly', 'normal', $4, $5, $6, '{}'::jsonb) RETURNING id`,
			tenant, pid, name, price, autoRenew, expired)
		ext := "lcfc-" + name + "-" + sfx
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, cycleRaceName, ext); err != nil {
			t.Fatal(err)
		}
		return id, ext
	}
	_, extA := inst("A", 0, true)     // 排在前面：自动续费成功后当场去上游续费同步
	siB, _ := inst("B", 10, true)     // 排在后面，开了自动续费，每期 10 元
	siC, extC := inst("C", 10, false) // 排在后面，没开自动续费

	// A 的上游续费同步进行中，客户给 B、C 各付了一张 1 个月的续费单
	renewedB, renewedC := false, false
	cycleRaceHook = func(ext string) {
		if ext == extA && !renewedB {
			renewedB = repo.NewServiceInstanceRepo().RenewServiceInstance(ctx, siB, "monthly", 1)
			renewedC = repo.NewServiceInstanceRepo().RenewServiceInstance(ctx, siC, "monthly", 1)
		}
	}
	defer func() { cycleRaceHook = nil }()

	cfg := &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}
	runBillingCycleCheck(ctx, cfg)
	if !renewedB || !renewedC {
		t.Fatalf("前置不成立：客户续费单没生效 B=%v C=%v", renewedB, renewedC)
	}

	want := expired.AddDate(0, 1, 0) // 客户付的那 1 期
	var expB, expC time.Time
	var stB, stC int16
	var charges int
	var balance string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status, expires_at FROM service_instances WHERE id = $1`, siB).Scan(&stB, &expB)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status, expires_at FROM service_instances WHERE id = $1`, siC).Scan(&stC, &expC)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM asset_transactions WHERE related_type = 'renewal' AND related_id = $1`, siB).Scan(&charges)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT balance::numeric::text FROM asset_accounts WHERE id = $1`, acct).Scan(&balance)
	t.Logf("B：自动续费扣款 %d 笔，余额 %s，到期 %s；C：status=%d，到期 %s，上游停机 %d 次（客户续到 %s）",
		charges, balance, expB.Local().Format("2006-01-02 15:04"), stC, expC.Local().Format("2006-01-02 15:04"),
		cycleRaceSuspend[extC], want.Format("2006-01-02 15:04"))
	if charges != 0 || !expB.Equal(want) || stB != repo.ServiceInstanceStatusActive {
		t.Errorf("B 客户刚续到 %s，到期处理不该再自动扣费、不该改到期：扣了 %d 笔，到期 %s，status=%d",
			want.Format("2006-01-02"), charges, expB.Local().Format("2006-01-02 15:04"), stB)
	}
	if stC != repo.ServiceInstanceStatusActive || !expC.Equal(want) || cycleRaceSuspend[extC] != 0 {
		t.Errorf("C 客户刚续到 %s，到期处理不该把它置成已过期、不该去上游停机：status=%d，上游停机 %d 次",
			want.Format("2006-01-02"), stC, cycleRaceSuspend[extC])
	}
}
