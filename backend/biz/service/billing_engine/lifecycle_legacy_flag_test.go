package billing_engine

// 历史退订失败标记只自动执行 7 天内的（复查 M1）：更老的不执行，只落一条「待人工」的退订任务供核对，
// 整批只告警一次。PVE 会把删掉的 VMID 给新机器，老标记再按编号去删可能删掉另一个客户的机器。
//
// 渠道用不了用「主机行指向一个不存在的插件」模拟，不连任何上游。需要真实 PostgreSQL；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"

	"github.com/prometheus/client_golang/prometheus"
)

func moneyAlertCount(t *testing.T, scenario string) float64 {
	t.Helper()
	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() != "billing_money_critical_failures_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			for _, lp := range m.GetLabel() {
				if lp.GetName() == "scenario" && lp.GetValue() == scenario {
					return m.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}

func TestLegacyTerminateFlagOnlyWithinSevenDays(t *testing.T) {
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
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfl-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfl') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfl', $1) RETURNING id`, "lcfl-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfl', $2) RETURNING id`, "lcfl-crt-"+sfx, gone)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfl', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfl-p-"+sfx)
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
	// 老代码打标记的格式：to_char(NOW(), 'YYYY-MM-DD"T"HH24:MI:SSOF')
	flagged := func(name string, failedAgo time.Duration) int64 {
		t.Helper()
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, extra, terminated_at)
			VALUES ($1, $2, $3, '{}'::jsonb, 4, 'prepaid', 'monthly', 'cancelled', 0,
			        jsonb_build_object('terminate_failed', true, 'terminate_error', 'x',
			                           'terminate_failed_at', to_char(NOW() - $4::interval, 'YYYY-MM-DD"T"HH24:MI:SSOF')),
			        NOW() - $4::interval) RETURNING id`, tenant, pid, name, fmt.Sprintf("%d seconds", int(failedAgo.Seconds())))
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'terminate_failed')`, id, gone, "ext-"+name); err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := flagged("old", 30*24*time.Hour)
	fresh := flagged("fresh", 2*24*time.Hour)

	type task struct {
		n                 int
		status, lastErr   string
		attempts, maxAtt  int
		trigger, staleKey string
	}
	taskOf := func(id int64) task {
		var tk task
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) OVER (), status, last_error, attempts, max_attempts,
			       COALESCE(request->>'trigger', ''), COALESCE(result->>'stale_legacy_flag', '')
			  FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'terminate' ORDER BY id DESC LIMIT 1`, id).
			Scan(&tk.n, &tk.status, &tk.lastErr, &tk.attempts, &tk.maxAtt, &tk.trigger, &tk.staleKey)
		return tk
	}

	alerts := moneyAlertCount(t, alert.ScenarioRemoteSyncFailed)
	runTerminateReconcile(ctx)

	// 超过 7 天：不执行，直接是「待人工」（次数记满，执行器不会认领），说明写清楚
	o := taskOf(old)
	if o.n != 1 || o.status != "failed" || o.attempts != o.maxAtt || o.staleKey != "true" ||
		o.trigger != "legacy_terminate_flag" || !strings.Contains(o.lastErr, "超过 7 天") {
		t.Errorf("超过 7 天的历史标记不应自动执行，应落一条待人工的退订任务: %+v", o)
	}
	// 7 天内：照旧转成退订任务并执行（渠道用不了，记第 1 次失败）
	if f := taskOf(fresh); f.n != 1 || f.trigger != "legacy_terminate_flag" || f.staleKey == "true" {
		t.Errorf("7 天内的历史标记应转成退订任务执行: %+v", f)
	}
	if got := moneyAlertCount(t, alert.ScenarioRemoteSyncFailed) - alerts; got != 1 {
		t.Errorf("超过 7 天的历史标记整批应只告警 1 次，得到 %v", got)
	}

	// 再跑一轮：不重复建任务、不再告警
	alerts = moneyAlertCount(t, alert.ScenarioRemoteSyncFailed)
	runTerminateReconcile(ctx)
	if o, f := taskOf(old), taskOf(fresh); o.n != 1 || f.n != 1 {
		t.Errorf("历史标记只应转一次: old=%d fresh=%d", o.n, f.n)
	}
	if got := moneyAlertCount(t, alert.ScenarioRemoteSyncFailed) - alerts; got != 0 {
		t.Errorf("第二轮不应再告警，得到 %v", got)
	}
}
