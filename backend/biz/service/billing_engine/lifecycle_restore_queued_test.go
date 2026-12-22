package billing_engine

// 客户付款请求里的结清恢复只排队、不等上游（复查 S6）：上游解除暂停卡住时，
// RestoreTenantInstancesQueued 也马上返回，本地已恢复运行，任务在后台执行，上游放行后完成。

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const slowFakeName = "lcfslowfake"

// slowFake 解除暂停卡住，直到测试放行（模拟上游很慢）。
type slowFake struct{ renewFake }

var (
	slowRelease    = make(chan struct{})
	slowUnsuspends atomic.Int64
)

func (*slowFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: slowFakeName, Type: plugin.TypeProvisioner, Title: "慢上游", Version: "0"}
}
func (*slowFake) Unsuspend(context.Context, plugin.ResourceRef) error {
	select {
	case <-slowRelease:
	case <-time.After(20 * time.Second):
	}
	slowUnsuspends.Add(1)
	return nil
}

func init() { plugin.Register(&slowFake{}) }

func TestRestoreQueuedDoesNotWaitForUpstream(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(ctx, slowFakeName, true); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), slowFakeName, false) }()

	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfq-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfq') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfq', $1) RETURNING id`, "lcfq-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfq', $2) RETURNING id`, "lcfq-crt-"+sfx, slowFakeName)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfq', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfq-p-"+sfx)
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()
	si := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
	                   billing_status, current_price, extra, suspended_at)
		VALUES ($1, $2, 'slow', '{}'::jsonb, 2, 'prepaid', 'monthly', 'grace_period', 0,
		        '{"overdue_since": "2026-01-01T00:00:00Z", "overdue_causes": {"invoice": true}, "suspension": {"code": "overdue"}}'::jsonb,
		        NOW()) RETURNING id`, tenant, pid)
	if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, 0, $3, 'active')`, si, slowFakeName, "ext-slow-"+sfx); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	RestoreTenantInstancesQueued(ctx, tenant) // 客户付款请求里调的就是它
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("付款请求里的结清恢复不应等上游，用了 %v", d)
	}
	var st int16
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM service_instances WHERE id = $1`, si).Scan(&st)
	if st != 1 {
		t.Fatalf("本地应已恢复运行，status=%d", st)
	}
	var (
		taskID  int64
		trigger string
	)
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT id, COALESCE(request->>'trigger', '') FROM provision_tasks
		WHERE service_instance_id = $1 AND verb = 'unsuspend'`, si).Scan(&taskID, &trigger); err != nil || trigger != "overdue_paid" {
		t.Fatalf("应排一条解除暂停任务（触发来源 overdue_paid）: id=%d trigger=%q err=%v", taskID, trigger, err)
	}

	// 上游放行：后台任务完成，上游只解除暂停一次
	close(slowRelease)
	deadline := time.Now().Add(15 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM provision_tasks WHERE id = $1`, taskID).Scan(&status)
		if status == "succeeded" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status != "succeeded" || slowUnsuspends.Load() != 1 {
		t.Fatalf("上游放行后解除暂停任务应完成、只调一次: status=%s calls=%d", status, slowUnsuspends.Load())
	}
}
