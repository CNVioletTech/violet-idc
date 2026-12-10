package billing_engine

// 自动续费走「先看上游到期日，不够才续」（复查 M3）：目标是本地续费后的新到期时间；
// 上游自己续过的不再续；同一天再跑一轮不重复续。

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const untilBEName = "lcfbeuntil"

// untilBE 实现 RenewerUntil 的假转售渠道（上游到期时间存在内存里，按月一期）。
type untilBE struct{ renewFake }

var (
	untilBEMu      sync.Mutex
	untilBEExpiry  = map[string]time.Time{}
	untilBERenewed = map[string]int{}
	untilBETargets = map[string][]time.Time{}
)

func (*untilBE) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: untilBEName, Type: plugin.TypeProvisioner, Title: "测试续到期", Version: "0"}
}
func (*untilBE) RenewUntil(_ context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	untilBEMu.Lock()
	defer untilBEMu.Unlock()
	untilBETargets[ref.ExternalID] = append(untilBETargets[ref.ExternalID], target.Until)
	due := untilBEExpiry[ref.ExternalID]
	n, after, err := plugin.RenewPeriods(due, target, plugin.MonthsStep(due, 1))
	if err != nil {
		return nil, err
	}
	untilBEExpiry[ref.ExternalID] = after
	untilBERenewed[ref.ExternalID] += n
	return &plugin.RenewOutcome{UpstreamBefore: due, Periods: n, UpstreamAfter: after}, nil
}

func init() { plugin.Register(&untilBE{}) }

func TestAutoRenewRenewsUpstreamOnlyWhenBehind(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(ctx, untilBEName, true); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), untilBEName, false) }()

	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfau-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfau') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfau', $1) RETURNING id`, "lcfau-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfau', $2) RETURNING id`, "lcfau-crt-"+sfx, untilBEName)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfau', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfau-p-"+sfx)
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()
	localExpires := time.Now().Add(-time.Hour).Truncate(time.Second)
	inst := func(name string, upstreamExpiry time.Time) (int64, string) {
		t.Helper()
		ext := "ext-" + name + "-" + sfx
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, auto_renew, expires_at, extra)
			VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'monthly', 'normal', 0, true, $4, '{}'::jsonb) RETURNING id`,
			tenant, pid, name, localExpires)
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, untilBEName, ext); err != nil {
			t.Fatal(err)
		}
		untilBEMu.Lock()
		untilBEExpiry[ext] = upstreamExpiry
		untilBEMu.Unlock()
		return id, ext
	}
	behindID, behind := inst("behind", localExpires)         // 上游和本地同一天到期：要续
	_, ahead := inst("ahead", localExpires.AddDate(0, 6, 0)) // 上游自己续过半年：不续

	cfg := &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}
	runBillingCycleCheck(ctx, cfg)
	runBillingCycleCheck(ctx, cfg) // 同一天再跑一轮

	var newExpires time.Time
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT expires_at FROM service_instances WHERE id = $1`, behindID).Scan(&newExpires)
	untilBEMu.Lock()
	defer untilBEMu.Unlock()
	if untilBERenewed[behind] != 1 {
		t.Errorf("上游落后的实例自动续费后上游应只续 1 期，得到 %d", untilBERenewed[behind])
	}
	if ts := untilBETargets[behind]; len(ts) != 1 || !ts[0].Equal(newExpires) {
		t.Errorf("目标应是本地续费后的新到期时间 %v，得到 %v", newExpires, ts)
	}
	if untilBERenewed[ahead] != 0 {
		t.Errorf("上游自己续过的不应再续，得到 %d 期", untilBERenewed[ahead])
	}
}
