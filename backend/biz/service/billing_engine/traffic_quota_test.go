package billing_engine

// #113：流量超额检查
//   - 魔方云实例本地最多只提醒：策略配的是 suspend / limit 也只发提醒、标记 alert、不停机不限速；
//   - 别的渠道照策略执行（这里用不挂渠道的实例走 suspend，只有本地暂停这一步）；
//   - 采样太旧（超过 trafficSampleMaxAge）不触发动作；
//   - 上月记了 limit 的魔方云实例，月初不再发「解除限速」（魔方云变配不认限速，从来没真限过）。
// 魔方云插件没有链进这个测试，实例上挂的主机行只用来认渠道；任何真发给魔方云的动作都会落一条失败任务，测试据此判断。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

func TestTrafficQuotaMofangAlertOnlyAndFreshness(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "futq-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'futq') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('futq', $1) RETURNING id`, "futq-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'futq', 'manual') RETURNING id`, "futq-crt-"+sfx)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'futq', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "futq-p-"+sfx)
	defer func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM tenant_messages WHERE tenant_id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM instance_metrics WHERE tenant_id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()

	// inst 一台运行中的实例：额度 100 GB、超额动作 action；prov 非空就挂一行主机（渠道 prov、外部 id 4242）；
	// usedGB >= 0 时落一条 age 之前的采样。
	inst := func(name, prov, action, extra string, usedGB float64, age time.Duration) int64 {
		t.Helper()
		specs := fmt.Sprintf(`{"traffic_quota_gb": "100", "traffic_over_action": %q, "traffic_limit_mbps": "5"}`, action)
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, extra, expires_at)
			VALUES ($1, $2, $3, $4, $5::jsonb, 1, 'prepaid', 'monthly', 'normal', 0, $6::jsonb, NOW() + interval '30 days') RETURNING id`,
			tenant, pid, name, "INS"+sfx[len(sfx)-12:]+name, specs, extra)
		if prov != "" {
			if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
				VALUES ($1, $2, 0, '4242', 'active')`, id, prov); err != nil {
				t.Fatal(err)
			}
		}
		if usedGB >= 0 {
			if _, err := pool.Exec(ctx, `INSERT INTO instance_metrics (service_instance_id, tenant_id, traffic_used_gb, granularity, collected_at)
				VALUES ($1, $2, $3, 'raw', NOW() - make_interval(secs => $4))`, id, tenant, usedGB, age.Seconds()); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	type state struct {
		status      int16
		month, done string
		tasks       int
		msg         string
	}
	get := func(id int64, name string) state {
		t.Helper()
		var s state
		if err := pool.QueryRow(ctx, `SELECT status, COALESCE(extra->>'traffic_over_month', ''), COALESCE(extra->>'traffic_over_action_done', ''),
		        (SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = si.id),
		        COALESCE((SELECT string_agg(content, ' | ') FROM tenant_messages
		                   WHERE tenant_id = si.tenant_id AND event = 'service.traffic_over' AND content LIKE '%「' || $2 || '」%'), '')
		   FROM service_instances si WHERE id = $1`, id, name).Scan(&s.status, &s.month, &s.done, &s.tasks, &s.msg); err != nil {
			t.Fatal(err)
		}
		return s
	}
	month := time.Now().Format("2006-01")

	mfSuspend := inst("mf-suspend", "mofang", "suspend", `{}`, 120, 10*time.Minute)
	mfLimit := inst("mf-limit", "mofang", "limit", `{}`, 150, 10*time.Minute)
	mfAlert := inst("mf-alert", "mofang", "alert", `{}`, 101, 10*time.Minute)
	localSuspend := inst("local-suspend", "", "suspend", `{}`, 120, 10*time.Minute) // 不挂渠道：照策略本地暂停
	stale := inst("stale", "", "suspend", `{}`, 500, trafficSampleMaxAge+time.Hour)
	under := inst("under", "mofang", "suspend", `{}`, 99, 10*time.Minute)
	// 上月因流量被「限速」过的魔方云实例（旧版本假限速留下的标记）：月初只清标记，不发解除限速
	lastMonth := time.Now().AddDate(0, -1, 0).Format("2006-01")
	mfOldLimit := inst("mf-old-limit", "mofang", "limit",
		fmt.Sprintf(`{"traffic_over_month": %q, "traffic_over_action_done": "limit"}`, lastMonth), -1, 0)

	runTrafficQuotaCheck(ctx, &config.BillingConfig{})

	for _, c := range []struct {
		id   int64
		name string
	}{{mfSuspend, "mf-suspend"}, {mfLimit, "mf-limit"}, {mfAlert, "mf-alert"}} {
		s := get(c.id, c.name)
		t.Logf("%s：%+v", c.name, s)
		if s.status != 1 || s.month != month || s.done != "alert" {
			t.Errorf("%s：魔方云实例应只提醒（仍运行中、本月标记 alert），得到 status=%d month=%q done=%q", c.name, s.status, s.month, s.done)
		}
		if s.tasks != 0 {
			t.Errorf("%s：魔方云实例不该有发往上游的动作，落了 %d 条任务", c.name, s.tasks)
		}
		if !strings.Contains(s.msg, "已发送提醒") || strings.Contains(s.msg, "已暂停服务") || strings.Contains(s.msg, "已限速") {
			t.Errorf("%s：客户通知应写「已发送提醒」，得到 %q", c.name, s.msg)
		}
	}
	if s := get(localSuspend, "local-suspend"); s.status != 2 || s.done != "suspend" || !strings.Contains(s.msg, "已暂停服务") {
		t.Errorf("非魔方云实例应照策略暂停：%+v", s)
	}
	if s := get(stale, "stale"); s.status != 1 || s.month != "" || s.msg != "" {
		t.Errorf("采样超过 %s 的不该触发动作：%+v", trafficSampleMaxAge, s)
	}
	if s := get(under, "under"); s.status != 1 || s.month != "" || s.msg != "" {
		t.Errorf("没超额的不该处理：%+v", s)
	}
	if s := get(mfOldLimit, "mf-old-limit"); s.month != "" || s.done != "" || s.tasks != 0 {
		t.Errorf("上月记了 limit 的魔方云实例：月初应只清标记、不发解除限速，得到 %+v", s)
	}

	// 下一轮：已经提醒过的本月不再发第二条；上一条超了、最近一条没查到已用（记 0）的不发，下一条查到了再发
	missed := inst("missed", "mofang", "alert", `{}`, 130, time.Hour)
	addSample := func(id int64, usedGB float64, age time.Duration) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO instance_metrics (service_instance_id, tenant_id, traffic_used_gb, granularity, collected_at)
			VALUES ($1, $2, $3, 'raw', NOW() - make_interval(secs => $4))`, id, tenant, usedGB, age.Seconds()); err != nil {
			t.Fatal(err)
		}
	}
	addSample(missed, 0, 10*time.Minute)
	addSample(mfAlert, 140, 5*time.Minute)
	runTrafficQuotaCheck(ctx, &config.BillingConfig{})
	if s := get(mfAlert, "mf-alert"); strings.Count(s.msg, "已发送提醒") != 1 {
		t.Errorf("本月已提醒过的不该再发：%q", s.msg)
	}
	if s := get(missed, "missed"); s.month != "" || s.msg != "" {
		t.Errorf("最近一条没查到已用流量的不该提醒：%+v", s)
	}
	addSample(missed, 131, time.Minute)
	runTrafficQuotaCheck(ctx, &config.BillingConfig{})
	if s := get(missed, "missed"); s.month != month || strings.Count(s.msg, "已发送提醒") != 1 {
		t.Errorf("下一轮查到了应提醒一条：%+v", s)
	}
}
