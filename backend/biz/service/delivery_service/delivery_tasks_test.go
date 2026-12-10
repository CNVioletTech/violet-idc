package delivery_service

// 开通任务的阶段推算 / 关闭 / 手动重试 / 「有渠道却被跳过」筛选（两个版本都跑）。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestProvisionTaskStages(t *testing.T) {
	f := setup(t)
	crtCh := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'ch', 'mofang') RETURNING id`, "dlv-ch"+f.sfx)
	crtNo := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'no', 'manual') RETURNING id`, "dlv-no"+f.sfx)
	cat := f.id(`INSERT INTO product_categories (name, code) VALUES ('dlv', $1) RETURNING id`, "dlv-cat"+f.sfx)
	pCh := f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status, auto_provision)
		VALUES ($1, $2, '有渠道', $3, '["prepaid"]'::jsonb, 1, true) RETURNING id`, cat, crtCh, "dlv-pch"+f.sfx)
	pNo := f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status, auto_provision)
		VALUES ($1, $2, '无渠道', $3, '["prepaid"]'::jsonb, 1, true) RETURNING id`, cat, crtNo, "dlv-pno"+f.sfx)
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "dlv-u"+f.sfx)
	tid := f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'dlv') RETURNING id`, uid)
	siCh := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type, status) VALUES ($1, $2, 'SI-ch', '{}', 'prepaid', 1) RETURNING id`, tid, pCh)
	siNo := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type, status) VALUES ($1, $2, 'SI-no', '{}', 'prepaid', 0) RETURNING id`, tid, pNo)
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM cloud_resource_types WHERE id IN (%d, %d)`, crtCh, crtNo),
		fmt.Sprintf(`DELETE FROM product_categories WHERE id = %d`, cat), fmt.Sprintf(`DELETE FROM products WHERE id IN (%d, %d)`, pCh, pNo),
		fmt.Sprintf(`DELETE FROM users WHERE id = %d`, uid), fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tid),
		fmt.Sprintf(`DELETE FROM service_instances WHERE id IN (%d, %d)`, siCh, siNo),
		fmt.Sprintf(`DELETE FROM service_instance_hosts WHERE service_instance_id IN (%d, %d)`, siCh, siNo),
		fmt.Sprintf(`DELETE FROM instance_action_logs WHERE service_instance_id IN (%d, %d)`, siCh, siNo),
		fmt.Sprintf(`DELETE FROM provision_task_reviews WHERE task_id IN (SELECT id FROM provision_tasks WHERE tenant_id = %d)`, tid),
		fmt.Sprintf(`DELETE FROM provision_tasks WHERE tenant_id = %d`, tid))

	task := func(si int64, verb, status string, attempts int, result string) int64 {
		return f.id(`INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
			next_run_at, request, result, last_error, actor_type, actor_id, created_at, updated_at)
			VALUES ($1, 0, $2, $3, $4, $5, 5, NOW() + interval '1 day', '{}'::jsonb, $6::jsonb, $7,
			        'system', 0, NOW(), NOW()) RETURNING id`, si, tid, verb, status, attempts, result, map[bool]string{true: "上游 500"}[status == "failed"])
	}
	tQueued := task(siCh, "provision", "queued", 0, "{}")
	tPolling := task(siCh, "provision", "polling", 0, "{}")
	tRetry := task(siCh, "suspend", "failed", 2, "{}")
	tManual := task(siNo, "provision", "failed", 5, "{}")
	tManual2 := task(siCh, "renew", "failed", 5, "{}")
	tSkipped := task(siCh, "provision", "succeeded", 1, `{"skipped":true,"auto_activated":true}`)
	tSkippedNoCh := task(siNo, "provision", "succeeded", 1, `{"skipped":true,"auto_activated":true}`)

	stageOf := func(id int64) string {
		d, fl := GetTask(f.ctx, id)
		if fl != nil {
			t.Fatalf("任务 %d: %+v", id, fl)
		}
		return d.Stage
	}
	for id, want := range map[int64]string{tQueued: StageQueued, tPolling: StageRunning, tRetry: StageRetrying,
		tManual: StageManual, tManual2: StageManual, tSkipped: StageSucceeded} {
		if got := stageOf(id); got != want {
			t.Fatalf("任务 %d 阶段 = %s，想要 %s", id, got, want)
		}
	}
	list, total, stats, fl := ListTasks(f.ctx, TaskFilter{TenantID: tid, Stage: StageManual})
	if fl != nil || total != 2 || stats[StageManual] != 2 || stats[StageQueued] != 1 || stats[StageRunning] != 1 || stats[StageRetrying] != 1 {
		t.Fatalf("按待人工筛 / 计数不对: total=%d stats=%v", total, stats)
	}
	if !list[0].Closable || !list[0].Retryable || list[0].ProductName == "" || list[0].TenantName != "dlv" {
		t.Fatalf("列表字段不对: %+v", list[0])
	}
	// 有渠道却被跳过并自动激活：只有 tSkipped
	sk, n, stats, _ := ListTasks(f.ctx, TaskFilter{TenantID: tid, SkippedWithChannel: true})
	if n != 1 || sk[0].ID != tSkipped || !sk[0].SkippedWithChannel || stats["skipped_with_channel"] != 1 {
		t.Fatalf("「有渠道却被跳过」筛选不对: n=%d stats=%v", n, stats)
	}
	if d, _ := GetTask(f.ctx, tSkippedNoCh); d.SkippedWithChannel {
		t.Fatal("没有渠道的商品被跳过是正常的，不该标出来")
	}

	// 关闭：只有待人工能关，必须写原因
	if _, fl := CloseTask(f.ctx, tRetry, 1, "x"); fl == nil || fl.Code != code.ProvisionTaskNotClosable {
		t.Fatalf("重试中的任务不应能关: %+v", fl)
	}
	if _, fl := CloseTask(f.ctx, tManual2, 1, " "); fl == nil || fl.Code != code.ProvisionTaskReasonNeeded {
		t.Fatalf("关闭必须写原因: %+v", fl)
	}
	if _, fl := NoteTask(f.ctx, tManual2, 1, "已联系上游客服"); fl != nil {
		t.Fatal(fl)
	}
	d, fl := CloseTask(f.ctx, tManual2, 1, "已在上游后台手工续费")
	if fl != nil || d.Stage != StageClosed || d.Review.CloseReason != "已在上游后台手工续费" || d.Review.Note != "已联系上游客服" {
		t.Fatalf("关闭后应为已关闭并带原因、保留备注: %+v %+v", d, fl)
	}
	if _, fl := CloseTask(f.ctx, tManual2, 1, "again"); fl == nil {
		t.Fatal("已关闭的不应能再关")
	}
	if _, fl := RetryTask(f.ctx, tQueued, 1); fl == nil || fl.Code != code.ProvisionTaskNotRetryable {
		t.Fatalf("排队中的任务不应能手动重试: %+v", fl)
	}

	// 待人工 → 手动重试：无渠道 + 自动开通的商品当场激活，任务归到「已完成」
	if _, fl := RetryTask(f.ctx, tManual, 7); fl != nil {
		t.Fatalf("手动重试失败: %+v", fl)
	}
	deadline := time.Now().Add(15 * time.Second)
	for stageOf(tManual) != StageSucceeded && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if got := stageOf(tManual); got != StageSucceeded {
		t.Fatalf("手动重试成功后应归到已完成，实际 %s", got)
	}
	var actor string
	var actorID int64
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT actor_type, actor_id FROM provision_tasks WHERE id = $1`, tManual).Scan(&actor, &actorID)
	if actor != "admin" || actorID != 7 {
		t.Fatalf("手动重试应记操作人: %s/%d", actor, actorID)
	}
	// 已关闭的任务手动重试：重新打开（关闭记录清掉、备注保留）
	if _, fl := RetryTask(f.ctx, tManual2, 7); fl != nil {
		t.Fatal(fl)
	}
	d, _ = GetTask(f.ctx, tManual2)
	if d.Review.ClosedAt != "" || d.Review.Note == "" {
		t.Fatalf("重试应清掉关闭记录、保留备注: %+v", d.Review)
	}
}
