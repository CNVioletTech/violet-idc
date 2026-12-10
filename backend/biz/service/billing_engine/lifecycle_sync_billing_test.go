package billing_engine

// 计费任务里的上游同步（批次 B 报告第六节第 1 条）：欠费暂停 / 欠费终止 / 到期停机 / 过期终止在渠道
// 用不了时不再悄悄跳过——本地照常变，上游那一步落成开通任务（以前欠费、过期终止上游报错也直接丢掉）；
// 升级前留下的退订失败标记转成退订任务，只转一次。
//
// 渠道用不了用「主机行指向一个不存在的插件」模拟，不连任何上游。只用 main 上就有的入口，
// 放到 main 原代码上跑会失败。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

func TestBillingLifecycleSyncNotSkipped(t *testing.T) {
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
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfb-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfb') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfb', $1) RETURNING id`, "lcfb-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfb', $2) RETURNING id`, "lcfb-crt-"+sfx, gone)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfb', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfb-p-"+sfx)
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

	// inst 一台「真开通过」的实例：主机行记着渠道（插件已不存在）和上游 ID
	inst := func(name string, status int16, billingStatus, extra string, expiresAt, suspendedAt any, autoRenew bool) int64 {
		t.Helper()
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, extra, expires_at, suspended_at, auto_renew)
			VALUES ($1, $2, $3, '{}'::jsonb, $4, 'prepaid', 'monthly', $5, 0, $6::jsonb, $7, $8, $9) RETURNING id`,
			tenant, pid, name, status, billingStatus, extra, expiresAt, suspendedAt, autoRenew)
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, gone, "ext-"+name); err != nil {
			t.Fatal(err)
		}
		return id
	}
	now := time.Now()
	longAgo := now.Add(-30 * 24 * time.Hour)
	overdueSince := fmt.Sprintf(`{"overdue_since": %q}`, now.Add(-10*24*time.Hour).Format(time.RFC3339))
	far := now.Add(30 * 24 * time.Hour)

	graceOver := inst("grace-over", 1, "overdue", overdueSince, far, nil, false)            // 欠费过宽限期 → 暂停
	retainOver := inst("retain-over", 2, "grace_period", `{}`, far, longAgo, false)         // 暂停过保留期 → 终止
	expired := inst("expired", 1, "normal", `{}`, now.Add(-time.Hour), nil, false)          // 到期没开自动续费 → 停机
	expiredLong := inst("expired-long", 3, "normal", `{}`, longAgo, nil, false)             // 过期过保留期 → 终止
	legacy := inst("legacy", 4, "cancelled", `{"terminate_failed": true}`, far, nil, false) // 升级前留下的退订失败标记

	cfg := &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}
	runOverdueCheck(ctx, cfg)
	runBillingCycleCheck(ctx, cfg)
	runTerminateReconcile(ctx)

	status := func(id int64) int16 {
		var st int16
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM service_instances WHERE id = $1`, id).Scan(&st)
		return st
	}
	type task struct {
		n                int
		status, lastErr  string
		trigger          string
		attempts, maxAtt int
	}
	taskOf := func(id int64, verb string) task {
		var tk task
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) OVER (), status, last_error, COALESCE(request->>'trigger', ''), attempts, max_attempts
			FROM provision_tasks WHERE service_instance_id = $1 AND verb = $2 ORDER BY id DESC LIMIT 1`, id, verb).
			Scan(&tk.n, &tk.status, &tk.lastErr, &tk.trigger, &tk.attempts, &tk.maxAtt)
		return tk
	}
	expect := func(name string, id int64, local int16, verb, trigger string) task {
		t.Helper()
		if st := status(id); st != local {
			t.Fatalf("%s：本地状态应照常变成 %d，得到 %d", name, local, st)
		}
		tk := taskOf(id, verb)
		if tk.n != 1 {
			// 不中断：把每条计费路径的结果都报出来
			t.Errorf("%s：渠道用不了时应落一条「%s」任务（以前悄悄跳过 / 报错直接丢掉），得到 %d 条", name, verb, tk.n)
			return tk
		}
		if tk.trigger != trigger {
			t.Fatalf("%s：任务触发来源应为 %s，得到 %q", name, trigger, tk.trigger)
		}
		return tk
	}
	unavailable := func(name string, tk task) {
		t.Helper()
		if tk.n == 0 {
			return
		}
		if tk.status != "failed" || tk.attempts != 1 || !strings.HasPrefix(tk.lastErr, "开通渠道不可用") {
			t.Fatalf("%s：任务应记第 1 次失败且写明渠道不可用: %+v", name, tk)
		}
	}
	unavailable("欠费暂停", expect("欠费暂停", graceOver, 2, "suspend", "overdue"))
	unavailable("欠费终止", expect("欠费终止", retainOver, 4, "terminate", "overdue"))
	unavailable("到期停机", expect("到期停机", expired, 3, "suspend", "expired"))
	unavailable("过期终止", expect("过期终止", expiredLong, 4, "terminate", "expired"))

	// 历史退订失败标记：转成退订任务交给执行器（不再在这里直接调上游、渠道用不了时当成功清标记）
	lt := expect("历史退订标记", legacy, 4, "terminate", "legacy_terminate_flag")
	if lt.n == 0 {
		return
	}
	if lt.maxAtt < 20 {
		t.Fatalf("退订任务应重试约 24 小时，max_attempts=%d", lt.maxAtt)
	}
	runTerminateReconcile(ctx)
	if tk := taskOf(legacy, "terminate"); tk.n != 1 {
		t.Fatalf("历史退订标记只应转一次，得到 %d 条", tk.n)
	}
}
