package billing_engine

// 结清欠费后上游解除暂停（主人 Q1 第 1 处）：以前 RestoreTenantInstances / clearInstanceOverdue
// 只把本地从欠费暂停改回运行中，上游机器一直停着。现在从「已暂停」拉回的实例走统一入口解除暂停，
// 失败（这里用「主机行指向不存在的插件」模拟渠道用不了）落任务重试；没被暂停过的不动上游。
//
// 只用 main 上就有的入口，放到 main 原代码上跑会失败。需要真实 PostgreSQL；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestRestoreAfterOverduePaidUnsuspendsUpstream(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	const gone = "lcf-gone-plugin"
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfr-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfr') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfr', $1) RETURNING id`, "lcfr-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfr', $2) RETURNING id`, "lcfr-crt-"+sfx, gone)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfr', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfr-p-"+sfx)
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
	// 欠费是账单逾期引起的（起因 invoice）；暂停的带欠费暂停标记（overdue_check 第 2 步写的）。
	// legacy：没有暂停标记、没记起因的老暂停（2.6.0.0 以前停的），结清后不自动解封（R2j）
	inst := func(name string, status int16, billingStatus string, legacy ...bool) int64 {
		t.Helper()
		var suspendedAt any
		extra := `{"overdue_since": "2026-01-01T00:00:00Z", "overdue_causes": {"invoice": true}}`
		if status == 2 {
			suspendedAt = time.Now()
			extra = `{"overdue_since": "2026-01-01T00:00:00Z", "overdue_causes": {"invoice": true}, "suspension": {"code": "overdue"}}`
		}
		if len(legacy) > 0 && legacy[0] {
			extra = `{"overdue_since": "2026-01-01T00:00:00Z"}`
		}
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, extra, suspended_at)
			VALUES ($1, $2, $3, '{}'::jsonb, $4, 'prepaid', 'monthly', $5, 0, $7::jsonb, $6)
			RETURNING id`, tenant, pid, name, status, billingStatus, suspendedAt, extra)
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, gone, "ext-"+name); err != nil {
			t.Fatal(err)
		}
		return id
	}
	suspended := inst("suspended", 2, "grace_period") // 欠费暂停中
	overdueOnly := inst("overdue-only", 1, "overdue") // 欠费但还没被暂停
	metered := inst("metered", 2, "grace_period")     // 按量实时扣费路径
	legacy := inst("legacy", 2, "grace_period", true) // 没有暂停标记的老暂停

	status := func(id int64) int16 {
		var st int16
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM service_instances WHERE id = $1`, id).Scan(&st)
		return st
	}
	unsuspendTask := func(id int64) (n int, lastErr, trigger string) {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) OVER (), last_error, COALESCE(request->>'trigger', '')
			FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'unsuspend' ORDER BY id DESC LIMIT 1`, id).Scan(&n, &lastErr, &trigger)
		return
	}

	// 租户没有未结清账单 → 结清恢复（PayInvoice / 自动扣款之后调的就是它）
	RestoreTenantInstances(ctx, tenant)
	if status(suspended) != 1 || status(overdueOnly) != 1 {
		t.Fatalf("本地应恢复运行: %d %d", status(suspended), status(overdueOnly))
	}
	if n, lastErr, trig := unsuspendTask(suspended); n != 1 || !strings.HasPrefix(lastErr, "开通渠道不可用") || trig != "overdue_paid" {
		t.Errorf("从欠费暂停拉回的实例上游应解除暂停（渠道用不了时落任务重试）: n=%d err=%q trigger=%q", n, lastErr, trig)
	}
	if n, _, _ := unsuspendTask(overdueOnly); n != 0 {
		t.Errorf("没被暂停过的实例不应去上游解除暂停，得到 %d 条任务", n)
	}
	if n, _, _ := unsuspendTask(legacy); status(legacy) != 2 || n != 0 {
		t.Errorf("没有暂停标记的老暂停（可能是流量超额或管理员停的）结清后不应自动解封：status=%d 解除暂停任务 %d 条", status(legacy), n)
	}

	// 按量实时扣费成功后的单实例恢复
	clearInstanceOverdue(ctx, tenant, metered)
	if status(metered) != 1 {
		t.Fatalf("按量路径本地应恢复运行: %d", status(metered))
	}
	if n, _, trig := unsuspendTask(metered); n != 1 || trig != "overdue_paid" {
		t.Errorf("按量路径从欠费暂停拉回的实例上游也应解除暂停: n=%d trigger=%q", n, trig)
	}

	// 幂等：再结清一次不会重复解除暂停
	RestoreTenantInstances(ctx, tenant)
	if n, _, _ := unsuspendTask(suspended); n != 1 {
		t.Errorf("重复结清不应重复解除暂停，得到 %d 条任务", n)
	}
}
