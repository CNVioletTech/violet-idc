package billing_engine

// renew-05 的存量数据和残留标记（2.6.0.2 exec 路复核问题 1、2）。
//
//  1. 管理员暂停的标记 extra.suspension 是 2.6.0.0 才有的，升级没有回填：从 2.5.x 升上来的站，挂着的违规 / 风控暂停
//     没有标记，到期后客户自己续费照样回到运行中、上游被解封。现在到期处理对「已暂停、账单正常、没有暂停标记、
//     不是流量停机」的机器补一份管理员暂停的标记再置已过期（宁可多当成管理员暂停，也别漏）。
//     流量停机（traffic_over_action_done = suspend、账单正常）不在此列，续费照旧恢复。欠着费、没有标记的（2.5.x 时欠费停机，
//     也可能是流量超额、管理员停的又欠了费，分不清）到期时记 extra.legacy_suspend，续费后回到已暂停、不自动解封、发提醒
//     （2.6.3.1 R3-3，和到期前付的 R2j 同一口径；以前当成欠费暂停，续费就恢复）。
//  2. 运行中的机器带着旧的管理员标记（2.6.0.2 到期留下标记后，同版本线回滚到 2.6.0.1 或升级窗口里由老进程处理了续费，
//     老进程把已过期改回运行中、extra 原样不动），下次正常到期、客户正常续费会被停在已暂停。现在到期时只有
//     「已暂停且是管理员暂停」的才留着标记，其余一律清掉。
//
// 实例都不挂开通渠道（manual），不连任何上游。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/suspendreason"
)

func TestExpiryMarksLegacyAdminSuspensionAndClearsStaleMarker(t *testing.T) {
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
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfl-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfl') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfl', $1) RETURNING id`, "lcfl-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfl', 'manual') RETURNING id`, "lcfl-crt-"+sfx)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfl', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfl-p-"+sfx)
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()

	// 都没开自动续费、刚到期
	inst := func(name string, status int16, billing, extra string, suspended bool) int64 {
		t.Helper()
		sus := "NULL"
		if suspended {
			sus = "NOW() - INTERVAL '30 days'"
		}
		return one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		              billing_status, current_price, extra, expires_at, suspended_at, auto_renew)
			VALUES ($1, $2, $3, '{}'::jsonb, $4, 'prepaid', 'monthly', $5, 10, $6::jsonb, NOW() - INTERVAL '1 hour', `+sus+`, false)
			RETURNING id`, tenant, pid, name, status, billing, extra)
	}
	stale := fmt.Sprintf(`{%q: %s}`, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, "违规，已暂停"))
	legacyAdmin := inst("legacy-admin", 2, "normal", `{}`, true)                                          // 2.5.x 时后台暂停，没有标记
	legacyOverdue := inst("legacy-overdue", 2, "overdue", `{}`, true)                                     // 2.5.x 时欠费停机
	legacyTraffic := inst("legacy-traffic", 2, "normal", `{"traffic_over_action_done": "suspend"}`, true) // 2.5.x 时流量停机
	staleRunning := inst("stale-running", 1, "normal", stale, false)                                      // 运行中，带着旧的管理员标记

	runBillingCycleCheck(ctx, &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7})
	state := func(id int64) (int16, string) {
		var st int16
		var sc string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status, COALESCE(extra->$2::text->>'code', '') FROM service_instances WHERE id = $1`,
			id, suspendreason.ExtraKey).Scan(&st, &sc)
		return st, sc
	}
	for name, c := range map[string]struct {
		id   int64
		code string
	}{
		"2.5.x 时后台暂停（没有标记）": {legacyAdmin, suspendreason.CodeAdmin},
		"2.5.x 时欠费停机":       {legacyOverdue, ""},
		"2.5.x 时流量停机":       {legacyTraffic, ""},
		"运行中带旧的管理员标记":       {staleRunning, ""},
	} {
		if st, sc := state(c.id); st != repo.ServiceInstanceStatusExpired || sc != c.code {
			t.Errorf("%s：到期后应是「已过期」、暂停标记 code=%q，得到 status=%d code=%q", name, c.code, st, sc)
		}
	}

	// 客户自己续费（续费单付款后 provisionRenew 调的就是这一句）
	siRepo := repo.NewServiceInstanceRepo()
	for name, c := range map[string]struct {
		id   int64
		want int16
	}{
		"2.5.x 时后台暂停（没有标记）": {legacyAdmin, repo.ServiceInstanceStatusSuspended},
		"2.5.x 时欠费停机":       {legacyOverdue, repo.ServiceInstanceStatusSuspended},
		"2.5.x 时流量停机":       {legacyTraffic, repo.ServiceInstanceStatusActive},
		"运行中带旧的管理员标记":       {staleRunning, repo.ServiceInstanceStatusActive},
	} {
		if !siRepo.RenewServiceInstance(ctx, c.id, "monthly", 1) {
			t.Fatalf("%s：续费失败", name)
		}
		st, sc := state(c.id)
		t.Logf("%s：客户续费后 status=%d code=%q", name, st, sc)
		if st != c.want {
			t.Errorf("%s：客户续费后应是 status=%d，得到 %d", name, c.want, st)
		}
	}
}
