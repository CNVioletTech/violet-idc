package billing_engine

// 自动续费同步上游（主人 Q1 第 2 处）：以前自动续费只延本地，转售上游那一份不续，到期照样停机。
// 现在每台自动续费成功的机器去上游续一个周期，只续一次——同一天再跑一轮、或从欠费停机拉回
// （解除暂停 + 续费）都不会多续。
//
// 用进程内的假渠道计数，不连任何上游。只用 main 上就有的入口，放到 main 原代码上跑会失败。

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

const renewFakeName = "lcfberenew"

// renewFake 转售渠道的假实现：按上游 ID 记每个动作的调用次数。
type renewFake struct{}

var renewFakeCalls sync.Map // "verb:externalID" -> int

func renewFakeCount(verb, ext string) int {
	v, _ := renewFakeCalls.Load(verb + ":" + ext)
	n, _ := v.(int)
	return n
}

func renewFakeHit(verb, ext string) {
	for {
		v, loaded := renewFakeCalls.LoadOrStore(verb+":"+ext, 1)
		if !loaded {
			return
		}
		if renewFakeCalls.CompareAndSwap(verb+":"+ext, v, v.(int)+1) {
			return
		}
	}
}

func (*renewFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: renewFakeName, Type: plugin.TypeProvisioner, Title: "测试转售渠道", Version: "0"}
}
func (*renewFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, fmt.Errorf("not used")
}
func (*renewFake) Suspend(_ context.Context, ref plugin.ResourceRef, _ string) error {
	renewFakeHit("suspend", ref.ExternalID)
	return nil
}
func (*renewFake) Unsuspend(_ context.Context, ref plugin.ResourceRef) error {
	renewFakeHit("unsuspend", ref.ExternalID)
	return nil
}
func (*renewFake) Terminate(_ context.Context, ref plugin.ResourceRef, _ string) error {
	renewFakeHit("terminate", ref.ExternalID)
	return nil
}
func (*renewFake) ChangePlan(_ context.Context, ref plugin.ResourceRef, _ map[string]any) error {
	renewFakeHit("changeplan", ref.ExternalID)
	return nil
}
func (*renewFake) Renew(_ context.Context, ref plugin.ResourceRef, _ string, _ int) error {
	renewFakeHit("renew", ref.ExternalID)
	return nil
}
func (*renewFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&renewFake{}) }

func TestAutoRenewSyncsUpstreamExactlyOnce(t *testing.T) {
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
	defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), renewFakeName, false) }()

	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfa-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfa') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfa', $1) RETURNING id`, "lcfa-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfa', $2) RETURNING id`, "lcfa-crt-"+sfx, renewFakeName)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfa', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfa-p-"+sfx)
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
	// 自动续费、价格 0（不扣余额，只看上游同步）、已到期
	inst := func(name string, status int16, billingStatus string) string {
		t.Helper()
		ext := "ext-" + name + "-" + sfx
		// 欠费停机的：自动续费扣不上进的欠费（起因 renew），宽限期满被欠费暂停（带欠费暂停标记）
		extra := `{}`
		if status == 2 {
			extra = `{"overdue_causes": {"renew": true}, "suspension": {"code": "overdue"}}`
		}
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, auto_renew, expires_at, extra)
			VALUES ($1, $2, $3, '{}'::jsonb, $4, 'prepaid', 'monthly', $5, 0, true, NOW() - INTERVAL '1 hour', $6::jsonb)
			RETURNING id`, tenant, pid, name, status, billingStatus, extra)
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, renewFakeName, ext); err != nil {
			t.Fatal(err)
		}
		return ext
	}
	running := inst("running", 1, "normal")      // 运行中，到期自动续费
	suspended := inst("suspended", 2, "overdue") // 欠费停机中，自动续费成功后拉回

	cfg := &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}
	runBillingCycleCheck(ctx, cfg)
	runBillingCycleCheck(ctx, cfg) // 同一天再跑一轮：已经延期了，不该再续

	if n := renewFakeCount("renew", running); n != 1 {
		t.Errorf("运行中的实例自动续费后应去上游续且只续一次，得到 %d 次", n)
	}
	if n := renewFakeCount("renew", suspended); n != 1 {
		t.Errorf("欠费停机的实例自动续费后应去上游续且只续一次，得到 %d 次", n)
	}
	if n := renewFakeCount("unsuspend", suspended); n != 1 {
		t.Errorf("欠费停机的实例自动续费后应解除暂停一次，得到 %d 次", n)
	}
	if n := renewFakeCount("unsuspend", running); n != 0 {
		t.Errorf("本来就在运行的实例不应解除暂停，得到 %d 次", n)
	}
}
