package delivery_service

// 开通任务列表里有「正常开通成功」的任务时也要列得出来（2.6.0.0 升级演练发现）：
// 有渠道的商品开通成功，任务结果里没有 skipped 键（只有跳过时才写），「有渠道却被跳过」那一列以前算成 NULL，
// 扫进 bool 报错，整页回「系统错误」，阶段计数也把这些任务漏掉。两个版本都跑。

import (
	"fmt"
	"testing"
)

func TestProvisionTaskListWithNormalSucceeded(t *testing.T) {
	f := setup(t)
	crt := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'ch', 'upstream') RETURNING id`, "dlv-ok"+f.sfx)
	cat := f.id(`INSERT INTO product_categories (name, code) VALUES ('dlv-ok', $1) RETURNING id`, "dlv-okcat"+f.sfx)
	p := f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status, auto_provision)
		VALUES ($1, $2, '转售', $3, '["prepaid"]'::jsonb, 1, true) RETURNING id`, cat, crt, "dlv-okp"+f.sfx)
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "dlv-oku"+f.sfx)
	tid := f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'dlv-ok') RETURNING id`, uid)
	si := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type, status) VALUES ($1, $2, 'SI-ok', '{}', 'prepaid', 1) RETURNING id`, tid, p)
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM cloud_resource_types WHERE id = %d`, crt),
		fmt.Sprintf(`DELETE FROM product_categories WHERE id = %d`, cat), fmt.Sprintf(`DELETE FROM products WHERE id = %d`, p),
		fmt.Sprintf(`DELETE FROM users WHERE id = %d`, uid), fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tid),
		fmt.Sprintf(`DELETE FROM service_instances WHERE id = %d`, si),
		fmt.Sprintf(`DELETE FROM provision_task_reviews WHERE task_id IN (SELECT id FROM provision_tasks WHERE tenant_id = %d)`, tid),
		fmt.Sprintf(`DELETE FROM provision_tasks WHERE tenant_id = %d`, tid))
	task := func(verb, result string) int64 {
		return f.id(`INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
			next_run_at, request, result, last_error, actor_type, actor_id, created_at, updated_at)
			VALUES ($1, 0, $2, $3, 'succeeded', 1, 5, NOW(), '{}'::jsonb, $4::jsonb, '', 'system', 0, NOW(), NOW()) RETURNING id`,
			si, tid, verb, result)
	}
	ok := task("provision", `{"status":"provisioning","external_id":"502","access":{"upstream_order_id":501}}`)
	renew := task("renew", `{"renew":{"periods":1},"inline":true}`)

	list, total, stats, fl := ListTasks(f.ctx, TaskFilter{TenantID: tid})
	if fl != nil {
		t.Fatalf("有正常开通成功的任务时列表报错: %+v", fl)
	}
	if total != 2 || len(list) != 2 || stats[StageSucceeded] != 2 || stats["skipped_with_channel"] != 0 {
		t.Fatalf("列表 / 计数不对: total=%d len=%d stats=%v", total, len(list), stats)
	}
	for _, it := range list {
		if it.SkippedWithChannel {
			t.Fatalf("正常开通成功的任务 %d 不该标成「有渠道却被跳过」", it.ID)
		}
	}
	for _, id := range []int64{ok, renew} {
		if d, fl := GetTask(f.ctx, id); fl != nil || d.Stage != StageSucceeded {
			t.Fatalf("任务 %d 详情: %+v %+v", id, d, fl)
		}
	}
	if sk, n, _, fl := ListTasks(f.ctx, TaskFilter{TenantID: tid, SkippedWithChannel: true}); fl != nil || n != 0 || len(sk) != 0 {
		t.Fatalf("「有渠道却被跳过」筛选不该带出正常成功的任务: n=%d %+v", n, fl)
	}
}
