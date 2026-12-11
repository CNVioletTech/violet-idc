package billing_engine

// #100 第 2 项：计费引擎自己暂停的实例记一份给客户看的暂停原因（extra.suspension），恢复时一起清。
//   - 欠费过了宽限期暂停 → overdue；结清恢复 → 清掉；
//   - 流量超额暂停 → traffic_over；月初恢复 → 清掉；
//   - 暂停中的实例到期置过期 → 清掉（客户看到「已过期」）；管理员暂停的标记留着（客户照样看到「已过期」），
//     客户之后自己续费据此回到已暂停、不解封（代码审查 renew-05，见 admin_suspend_expire_renew_test.go）；
//   - 欠费暂停的实例自动续费成功恢复 → 清掉；管理员暂停的自动续费不解封，原因也留着。
// 实例都不挂开通渠道（没有主机行），不连任何上游。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/suspendreason"
)

func TestSuspendReasonRecordedAndCleared(t *testing.T) {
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
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "fusr-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'fusr') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('fusr', $1) RETURNING id`, "fusr-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'fusr', 'manual') RETURNING id`, "fusr-crt-"+sfx)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'fusr', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "fusr-p-"+sfx)
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()
	inst := func(name string, status int16, billingStatus, extra string, expiresAt any, autoRenew bool) int64 {
		t.Helper()
		return one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, extra, expires_at, suspended_at, auto_renew)
			VALUES ($1, $2, $3, '{}'::jsonb, $4::smallint, 'prepaid', 'monthly', $5, 0, $6::jsonb, $7,
			        CASE WHEN $4::smallint = 2 THEN NOW() END, $8) RETURNING id`,
			tenant, pid, name, status, billingStatus, extra, expiresAt, autoRenew)
	}
	type row struct {
		status int16
		code   string
		has    bool
		text   string
	}
	get := func(id int64) row {
		t.Helper()
		var r row
		var billing string
		var extra map[string]any
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT status, billing_status, COALESCE(extra, '{}'::jsonb),
		        COALESCE(extra->$2->>'code', ''), COALESCE(extra, '{}'::jsonb) ? $2
		   FROM service_instances WHERE id = $1`, id, suspendreason.ExtraKey).Scan(&r.status, &billing, &extra, &r.code, &r.has); err != nil {
			t.Fatal(err)
		}
		r.text = suspendreason.Text(r.status, billing, extra)
		return r
	}
	expect := func(what string, id int64, status int16, code, text string) {
		t.Helper()
		r := get(id)
		t.Logf("%s：status=%d code=%q 客户看到=%q", what, r.status, r.code, r.text)
		if r.status != status {
			t.Errorf("%s：状态应为 %d，得到 %d", what, status, r.status)
		}
		if code == "" && r.has {
			t.Errorf("%s：extra.%s 应已清掉，还在（code=%q）", what, suspendreason.ExtraKey, r.code)
		}
		if code != "" && r.code != code {
			t.Errorf("%s：extra.%s.code 应为 %q，得到 %q", what, suspendreason.ExtraKey, code, r.code)
		}
		if r.text != text {
			t.Errorf("%s：客户看到的原因应为 %q，得到 %q", what, text, r.text)
		}
	}

	now := time.Now()
	far := now.Add(30 * 24 * time.Hour)
	overdueSince := fmt.Sprintf(`{"overdue_since": %q}`, now.Add(-10*24*time.Hour).Format(time.RFC3339))
	adminSus := fmt.Sprintf(`{%q: %s}`, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, "管理员给客户的说明"))
	overdueSus := fmt.Sprintf(`{"overdue_since": %q, %q: %s}`, now.Add(-10*24*time.Hour).Format(time.RFC3339),
		suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeOverdue, ""))

	cfg := &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}

	// 欠费过宽限期 → 暂停；结清 → 恢复（restorePre 是暂停时已经记了原因的，单独核对清除那一步）
	graceOver := inst("grace-over", 1, "overdue", overdueSince, far, false)
	runOverdueCheck(ctx, cfg)
	expect("欠费过宽限期暂停", graceOver, 2, suspendreason.CodeOverdue, suspendreason.TextOverdue)
	restorePre := inst("restore-pre", 2, "grace_period", overdueSus, far, false)
	RestoreTenantInstances(ctx, tenant)
	expect("结清后恢复", graceOver, 1, "", "")
	expect("结清后恢复（暂停时已记原因）", restorePre, 1, "", "")

	// 流量超额 → 暂停；月初 → 恢复（trafficPre 同理）
	month := now.Format("2006-01")
	traffic := inst("traffic", 1, "normal", `{}`, far, false)
	handleTrafficOver(ctx, traffic, tenant, "traffic", "suspend", "", 120, 100, month)
	expect("流量超额暂停", traffic, 2, suspendreason.CodeTraffic, suspendreason.TextTraffic)
	trafficPre := inst("traffic-pre", 2, "normal", fmt.Sprintf(`{"traffic_over_month": %q, "traffic_over_action_done": "suspend", %q: %s}`,
		month, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeTraffic, "")), far, false)
	trafficQuotaReset(ctx, now.AddDate(0, 1, 0).Format("2006-01"))
	expect("月初恢复", traffic, 1, "", "")
	expect("月初恢复（暂停时已记原因）", trafficPre, 1, "", "")

	// 到期：暂停中的置过期；欠费暂停的自动续费成功恢复；管理员暂停的自动续费不解封、原因留着
	expiring := inst("expiring", 2, "normal", adminSus, now.Add(-time.Hour), false)
	expiringOverdue := inst("expiring-overdue", 2, "grace_period", overdueSus, now.Add(-time.Hour), false)
	renewOverdue := inst("renew-overdue", 2, "grace_period", overdueSus, now.Add(-time.Hour), true)
	renewAdmin := inst("renew-admin", 2, "normal", adminSus, now.Add(-time.Hour), true)
	runBillingCycleCheck(ctx, cfg)
	expect("管理员暂停中到期置过期（标记留着）", expiring, 3, suspendreason.CodeAdmin, "")
	expect("欠费暂停中到期置过期", expiringOverdue, 3, "", "")
	expect("欠费暂停自动续费恢复", renewOverdue, 1, "", "")
	expect("管理员暂停自动续费不解封", renewAdmin, 2, suspendreason.CodeAdmin, "管理员给客户的说明")
}
