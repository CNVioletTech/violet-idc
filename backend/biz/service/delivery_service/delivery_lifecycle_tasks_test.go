package delivery_service

// 开通任务页里的生命周期同步任务：触发来源、「渠道不可用」标记与筛选、待人工按动作分的条数、
// 关闭退订任务清掉实例的退订失败标记（两个版本都跑）。

import (
	"fmt"
	"testing"

	"Printf/backend_template/internal/globals"
)

func TestLifecycleTasksOnTaskPage(t *testing.T) {
	f := setup(t)
	crt := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lc', 'mofang') RETURNING id`, "dlv-lc"+f.sfx)
	cat := f.id(`INSERT INTO product_categories (name, code) VALUES ('dlv-lc', $1) RETURNING id`, "dlv-lc-cat"+f.sfx)
	pid := f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, '生命周期', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "dlv-lc-p"+f.sfx)
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "dlv-lc-u"+f.sfx)
	tid := f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'dlv-lc') RETURNING id`, uid)
	si := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type, status, extra)
		VALUES ($1, $2, 'SI-lc', '{}', 'prepaid', 4, '{"terminate_failed": true, "terminate_error": "x"}'::jsonb) RETURNING id`, tid, pid)
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM cloud_resource_types WHERE id = %d`, crt),
		fmt.Sprintf(`DELETE FROM product_categories WHERE id = %d`, cat), fmt.Sprintf(`DELETE FROM products WHERE id = %d`, pid),
		fmt.Sprintf(`DELETE FROM users WHERE id = %d`, uid), fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tid),
		fmt.Sprintf(`DELETE FROM service_instances WHERE id = %d`, si),
		fmt.Sprintf(`DELETE FROM service_instance_hosts WHERE service_instance_id = %d`, si),
		fmt.Sprintf(`DELETE FROM provision_task_reviews WHERE task_id IN (SELECT id FROM provision_tasks WHERE tenant_id = %d)`, tid),
		fmt.Sprintf(`DELETE FROM provision_tasks WHERE tenant_id = %d`, tid))
	if _, err := globals.DB.Pool.Exec(f.ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, external_id, provision_status)
		VALUES ($1, 'mofang', 'ext-lc', 'terminate_failed')`, si); err != nil {
		t.Fatal(err)
	}

	task := func(verb, trigger, lastErr string, attempts int, result string) int64 {
		return f.id(`INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
			next_run_at, request, result, last_error, actor_type, actor_id, created_at, updated_at)
			VALUES ($1, 0, $2, $3, 'failed', $4, 5, NOW() + interval '1 day', jsonb_build_object('trigger', $5::text), $6::jsonb, $7,
			        'system', 0, NOW(), NOW()) RETURNING id`, si, tid, verb, attempts, trigger, result, lastErr)
	}
	tTerm := task("terminate", "overdue", "开通渠道不可用：接入点 #9「x」已停用", 5, "{}")
	tSusp := task("suspend", "expired", "上游 500", 5, `{"upstream_called": true}`)
	tRenew := task("renew", "renew", "开通渠道不可用：开通插件「x」未启用", 2, "{}")
	tRequeued := task("unsuspend", "overdue_paid", "", 0, `{"auto_requeued_at": "2026-12-03T10:00:00+08:00", "upstream_called": true}`)

	// 字段
	d, fl := GetTask(f.ctx, tTerm)
	if fl != nil {
		t.Fatal(fl)
	}
	if d.Trigger != "overdue" || d.TriggerLabel != "欠费" || !d.ChannelUnavailable || d.UpstreamCalled {
		t.Fatalf("退订任务字段不对: trigger=%s/%s channel_unavailable=%v upstream_called=%v", d.Trigger, d.TriggerLabel, d.ChannelUnavailable, d.UpstreamCalled)
	}
	if d2, _ := GetTask(f.ctx, tSusp); d2.ChannelUnavailable || !d2.UpstreamCalled || d2.TriggerLabel != "到期未续费" {
		t.Fatalf("上游报错的暂停任务字段不对: %+v", d2.TaskItem)
	}

	// 系统自动重排过的任务带 auto_requeued_at
	if d3, _ := GetTask(f.ctx, tRequeued); d3.AutoRequeuedAt == "" || d3.TriggerLabel != "结清欠费" {
		t.Fatalf("自动重排过的任务应带 auto_requeued_at: %q %q", d3.AutoRequeuedAt, d3.TriggerLabel)
	}
	if d.AutoRequeuedAt != "" {
		t.Fatalf("没自动重排过的任务 auto_requeued_at 应为空: %q", d.AutoRequeuedAt)
	}

	// 筛选：渠道不可用、触发来源
	list, n, _, fl := ListTasks(f.ctx, TaskFilter{TenantID: tid, ChannelUnavailable: true})
	if fl != nil || n != 2 || len(list) != 2 || list[0].ID != tRenew || list[1].ID != tTerm {
		t.Fatalf("渠道不可用筛选应得退订、续费同步 2 条，得到 %d", n)
	}
	if _, n, _, _ = ListTasks(f.ctx, TaskFilter{TenantID: tid, Trigger: "expired"}); n != 1 {
		t.Fatalf("按触发来源筛 expired 应得 1 条，得到 %d", n)
	}

	// 待人工按动作分：退订、暂停各 1（续费同步还在重试中，不算）；动作筛选不影响分组
	mv := ManualByVerb(f.ctx, TaskFilter{TenantID: tid, Verb: "suspend"})
	if mv["terminate"] != 1 || mv["suspend"] != 1 || mv["renew"] != 0 {
		t.Fatalf("待人工按动作分不对: %v", mv)
	}

	// 关闭退订任务 = 已在上游手工处理：实例的退订失败标记清掉，主机行复位
	if _, fl := CloseTask(f.ctx, tTerm, 1, "已在上游手工删除"); fl != nil {
		t.Fatalf("关闭退订任务: %+v", fl)
	}
	var (
		flagged bool
		hs      string
	)
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE((extra->>'terminate_failed')::boolean, false) FROM service_instances WHERE id = $1`, si).Scan(&flagged)
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT provision_status FROM service_instance_hosts WHERE service_instance_id = $1`, si).Scan(&hs)
	if flagged || hs != "none" {
		t.Fatalf("关闭退订任务后应清标记、主机行复位: flagged=%v host=%s", flagged, hs)
	}
}
