package service_instance_service

// 渠道恢复后自动重排待人工的任务（主人 Q2）：开通、暂停、解除暂停、退订、变配重排一次；
// 续费同步、已关闭的、超过 7 天的、上游报错（不是渠道不可用）的都不动；每条最多自动重排一次。

import (
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
)

func TestRequeueRecoveredChannelTasks(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)

	ep := f.endpoint(syncFakeName, true)
	pid := f.product(syncFakeName, ep)
	inst := make([]*entity.ServiceInstance, 7)
	for i := range inst {
		inst[i] = f.buyActive(pid)
	}
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, ep)
	// 置成暂停时顺带标欠费（这里的暂停都按欠费暂停发，欠费结清了的欠费暂停会按过时作废，R2d）
	setLocal := func(id int64, st int16) {
		f.exec(`UPDATE service_instances SET status = $2::smallint,
		        billing_status = CASE WHEN $2::smallint = 2 THEN 'overdue' ELSE billing_status END WHERE id = $1`, id, st)
	}
	// manual 把任务直接推到「待人工」（省掉 1.5 小时的退避）
	manual := func(id int64) {
		f.exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = $1`, id)
	}
	sync := func(si *entity.ServiceInstance, req SyncRequest) int64 {
		t.Helper()
		o := SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), req)
		if o.TaskID == 0 {
			t.Fatalf("%s 应落任务: %+v", req.Verb, o)
		}
		manual(o.TaskID)
		return o.TaskID
	}

	setLocal(inst[0].Id, repo.ServiceInstanceStatusSuspended)
	tSusp := sync(inst[0], SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
	setLocal(inst[1].Id, repo.ServiceInstanceStatusTerminated)
	tTerm := sync(inst[1], SyncRequest{Verb: VerbTerminate, Trigger: TriggerCustomer})
	tPlan := sync(inst[2], SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"cpu": 4}})
	tRenew := sync(inst[3], SyncRequest{Verb: VerbRenew, Trigger: TriggerRenew, BillingCycle: "monthly", Periods: 1})
	setLocal(inst[4].Id, repo.ServiceInstanceStatusSuspended)
	tClosed := sync(inst[4], SyncRequest{Verb: VerbSuspend, Trigger: TriggerAdmin})
	f.exec(`INSERT INTO provision_task_reviews (task_id, closed_at, closed_by, close_reason, created_at, updated_at)
		VALUES ($1, NOW(), 1, '已在上游手工关机', NOW(), NOW())`, tClosed)
	setLocal(inst[5].Id, repo.ServiceInstanceStatusSuspended)
	tOld := sync(inst[5], SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
	f.exec(`UPDATE provision_tasks SET finished_at = NOW() - INTERVAL '8 days' WHERE id = $1`, tOld)
	setLocal(inst[6].Id, repo.ServiceInstanceStatusSuspended)
	tUpErr := sync(inst[6], SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
	f.exec(`UPDATE provision_tasks SET last_error = '上游 500' WHERE id = $1`, tUpErr)

	// 开通任务：商品绑到停用的接入点下单，开通失败转待人工
	epProv := f.endpoint(syncFakeName, false)
	siProv := f.buy(f.product(syncFakeName, epProv))
	tProv := f.waitTask(siProv.Id).Id
	manual(tProv)

	// 渠道还没恢复：一条都不动
	if n := RequeueRecoveredChannelTasks(ctx); n != 0 {
		t.Fatalf("渠道还用不了时不应重排，得到 %d", n)
	}

	// 渠道恢复
	f.exec(`UPDATE provisioner_endpoints SET enabled = true, updated_at = NOW() WHERE id IN ($1, $2)`, ep, epProv)
	if n := RequeueRecoveredChannelTasks(ctx); n != 4 {
		t.Fatalf("应自动重排暂停、退订、变配、开通共 4 条，得到 %d", n)
	}
	runUntilSettled(f, tSusp, tTerm, tPlan, tProv) // 重排只放回队列，由执行器取走执行
	for name, id := range map[string]int64{"暂停": tSusp, "退订": tTerm, "变配": tPlan, "开通": tProv} {
		tk := f.task(id)
		if tk.Status != entity.TaskStatusSucceeded {
			t.Errorf("%s：渠道恢复后自动重排应执行成功，得到 %s %s", name, tk.Status, tk.LastError)
		}
		if anyToMap(tk.Result)["auto_requeued_at"] == nil {
			t.Errorf("%s：应记下 auto_requeued_at，任务页据此标出「系统自动重排过」", name)
		}
	}
	if st := instanceStatus(ctx, siProv.Id); st != repo.ServiceInstanceStatusActive {
		t.Errorf("开通任务自动重排后实例应激活，status=%d", st)
	}
	for name, id := range map[string]int64{"续费同步": tRenew, "已关闭": tClosed, "超过 7 天": tOld, "上游报错": tUpErr} {
		tk := f.task(id)
		if tk.Status != entity.TaskStatusFailed || tk.Attempts != tk.MaxAttempts || anyToMap(tk.Result)["auto_requeued_at"] != nil {
			t.Errorf("%s：不应自动重排，得到 %s attempts=%d result=%v", name, tk.Status, tk.Attempts, tk.Result)
		}
	}

	// 每条最多自动重排一次：同一条再次因渠道不可用转待人工，不会被再排
	f.exec(`UPDATE provision_tasks SET status = 'failed', attempts = max_attempts, finished_at = NOW(),
	           last_error = '开通渠道不可用：接入点 #0 已停用' WHERE id = $1`, tSusp)
	setLocal(inst[0].Id, repo.ServiceInstanceStatusSuspended)
	if n := RequeueRecoveredChannelTasks(ctx); n != 0 {
		t.Fatalf("自动重排过的任务不应再被自动重排，得到 %d", n)
	}

	// 续费同步只能手动重试
	if err := RetryTaskByID(ctx, tRenew, TaskActor{Type: entity.ActorAdmin, ID: 1}); err != nil {
		t.Fatalf("续费同步手动重试: %v", err)
	}
	waitSettled(f, tRenew)
	if tk := f.task(tRenew); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("续费同步手动重试应成功: %s %s", tk.Status, tk.LastError)
	}
}

// 候选按 id 翻页看完（复查 S4）：长期坏掉的渠道攒了一页以上的待人工任务时，别的渠道恢复后
// 它的任务（id 更大）也要能被重排。以前只取 id 最小的一页，后面的永远排不上。
func TestRequeueNotStarvedByDeadChannel(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	old := requeueBatch
	requeueBatch = 2
	t.Cleanup(func() { requeueBatch = old })

	ep := f.endpoint(syncFakeName, true)
	pid := f.product(syncFakeName, ep)
	manualTask := func(siID int64) int64 {
		return f.id(`INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, attempts, max_attempts,
			next_run_at, last_error, finished_at) VALUES ($1, $2, 'suspend', 'failed', 5, 5, NOW(),
			'开通渠道不可用：开通插件「x」未启用', NOW()) RETURNING id`, siID, f.tenant)
	}
	// 3 台挂在一个已经没有的渠道上（主机行指向不存在的插件），任务 id 在前
	var dead []int64
	for i := 0; i < 3; i++ {
		si := f.buyActive(pid)
		f.exec(`UPDATE service_instance_hosts SET provisioner = 'lcf-dead-plugin', endpoint_id = 0 WHERE service_instance_id = $1`, si.Id)
		f.exec(`UPDATE service_instances SET status = 2 WHERE id = $1`, si.Id)
		dead = append(dead, manualTask(si.Id))
	}
	// 1 台的渠道（接入点）已经恢复，任务 id 在最后
	good := f.buyActive(pid)
	f.exec(`UPDATE service_instances SET status = 2 WHERE id = $1`, good.Id)
	tGood := manualTask(good.Id)

	if n := RequeueRecoveredChannelTasks(ctx); n != 1 {
		t.Fatalf("恢复了的渠道上的任务应被重排（候选要翻页看完），得到 %d", n)
	}
	runUntilSettled(f, tGood)
	if tk := f.task(tGood); tk.Status != entity.TaskStatusSucceeded || anyToMap(tk.Result)["auto_requeued_at"] == nil {
		t.Fatalf("恢复了的渠道上的任务应自动重排并执行成功: %s %s", tk.Status, tk.LastError)
	}
	for _, id := range dead {
		if tk := f.task(id); tk.Status != entity.TaskStatusFailed || anyToMap(tk.Result)["auto_requeued_at"] != nil {
			t.Fatalf("渠道还用不了的任务不应重排: %+v", tk)
		}
	}
}

// 一轮看不完的候选下一轮接着看（复查 S4 遗留）：坏渠道的候选超过一轮的上限时，以前每轮都从 id 最小的看起，
// 排在它们后面的、渠道已经恢复的任务永远看不到；现在从上一轮停下的地方接着看，第二轮就轮到它。
func TestRequeueResumesAcrossRounds(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	oldBatch, oldMax, oldCursor := requeueBatch, requeueScanMax, requeueCursor
	requeueBatch, requeueScanMax = 2, 4 // 一轮最多看 4 条
	t.Cleanup(func() { requeueBatch, requeueScanMax, requeueCursor = oldBatch, oldMax, oldCursor })

	ep := f.endpoint(syncFakeName, true)
	pid := f.product(syncFakeName, ep)
	manualTask := func(siID int64) int64 {
		return f.id(`INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, attempts, max_attempts,
			next_run_at, last_error, finished_at) VALUES ($1, $2, 'suspend', 'failed', 5, 5, NOW(),
			'开通渠道不可用：开通插件「x」未启用', NOW()) RETURNING id`, siID, f.tenant)
	}
	// 5 台挂在已经没有的渠道上（任务 id 在前），比一轮能看的 4 条还多
	var dead []int64
	for i := 0; i < 5; i++ {
		si := f.buyActive(pid)
		f.exec(`UPDATE service_instance_hosts SET provisioner = 'lcf-dead-plugin', endpoint_id = 0 WHERE service_instance_id = $1`, si.Id)
		f.exec(`UPDATE service_instances SET status = 2 WHERE id = $1`, si.Id)
		dead = append(dead, manualTask(si.Id))
	}
	good := f.buyActive(pid)
	f.exec(`UPDATE service_instances SET status = 2 WHERE id = $1`, good.Id)
	tGood := manualTask(good.Id)
	requeueCursor = dead[0] - 1 // 从这批候选看起（库里别的测试留下的候选不掺进来）

	// 第 1 轮：看了 4 条坏渠道的，到上限停下
	if n := RequeueRecoveredChannelTasks(ctx); n != 0 || requeueCursor != dead[3] {
		t.Fatalf("第 1 轮应只看到前 4 条坏渠道的任务、停在第 4 条: 重排 %d 条，停在 %d（第 4 条 %d）", n, requeueCursor, dead[3])
	}
	// 第 2 轮：从第 5 条接着看，轮到渠道已经恢复的那条
	if n := RequeueRecoveredChannelTasks(ctx); n != 1 {
		t.Fatalf("第 2 轮应接着往后看、重排渠道已恢复的任务，得到 %d", n)
	}
	runUntilSettled(f, tGood)
	if tk := f.task(tGood); tk.Status != entity.TaskStatusSucceeded || anyToMap(tk.Result)["auto_requeued_at"] == nil {
		t.Fatalf("渠道已恢复的任务应自动重排并执行成功: %s %s", tk.Status, tk.LastError)
	}
	for _, id := range dead {
		if tk := f.task(id); tk.Status != entity.TaskStatusFailed || anyToMap(tk.Result)["auto_requeued_at"] != nil {
			t.Fatalf("渠道还用不了的任务不应重排: %+v", tk)
		}
	}
}

// 已经发到过上游的任务不自动重排（代码审查 2026-12-10 upgrade-10）：一条变配前面几次已经发到上游
// （上游报错或超时，其实可能已经生效），后来接入点被停用、最后一次失败记成「开通渠道不可用」转待人工。
// 渠道恢复后不能再自动做一遍（转售渠道可能再下一张上游单），只能管理员核对后手动重试或关闭。
// 一次都没发到上游的照旧自动重排。
func TestRequeueSkipsTasksSentUpstream(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	t.Cleanup(func() { syncFakeFail.Store(false) })

	ep := f.endpoint(syncFakeName, true)
	pid := f.product(syncFakeName, ep)
	sent, unsent := f.buyActive(pid), f.buyActive(pid)
	plan := func(si *entity.ServiceInstance) int64 {
		t.Helper()
		o := SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"cpu": 4}})
		if o.TaskID == 0 {
			t.Fatalf("变配应落任务: %+v", o)
		}
		return o.TaskID
	}
	// sent：当场发到上游，上游报错，记下 upstream_called、直接待人工（A2）
	syncFakeFail.Store(true)
	tSent := plan(sent)
	syncFakeFail.Store(false)
	if tk := f.task(tSent); tk.Attempts != tk.MaxAttempts || anyToMap(tk.Result)["upstream_called"] != true {
		t.Fatalf("前置条件：当场发到上游失败的变配应直接待人工，得到 %d/%d %v", tk.Attempts, tk.MaxAttempts, tk.Result)
	}
	// 之后接入点被停用，管理员手动重试 sent（upstream_called 留着）、unsent 当场同步：都是「开通渠道不可用」
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, ep)
	f.exec(`UPDATE provision_tasks SET attempts = 0, finished_at = NULL, next_run_at = NOW() WHERE id = $1`, tSent)
	f.runTaskNow(tSent)
	tUnsent := plan(unsent)
	for _, id := range []int64{tSent, tUnsent} { // 重试用尽转待人工（省掉 1.5 小时的退避）
		f.exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = $1`, id)
	}
	if tk := f.task(tSent); !strings.HasPrefix(tk.LastError, "开通渠道不可用") || anyToMap(tk.Result)["upstream_called"] != true {
		t.Fatalf("前置条件：sent 的任务应发到过上游、最后一次失败是渠道不可用，得到 %q %v", tk.LastError, tk.Result)
	}

	f.exec(`UPDATE provisioner_endpoints SET enabled = true, updated_at = NOW() WHERE id = $1`, ep)
	RequeueRecoveredChannelTasks(ctx)
	if tk := f.task(tSent); tk.Status != entity.TaskStatusFailed || tk.Attempts != tk.MaxAttempts || anyToMap(tk.Result)["auto_requeued_at"] != nil {
		t.Fatalf("发到过上游的变配不应自动重排，得到 %s attempts=%d result=%v", tk.Status, tk.Attempts, tk.Result)
	}
	if tk := f.task(tUnsent); anyToMap(tk.Result)["auto_requeued_at"] == nil {
		t.Fatalf("一次都没发到上游的变配应自动重排，得到 %s %v", tk.Status, tk.Result)
	}
}

// 渠道恢复后的自动重排只改状态、不立刻执行（代码审查 2026-12-10 upgrade-11）：以前每重排一条就起一个协程
// 立即执行，一个接入点攒了几百条待人工任务时，恢复后第一轮几百个请求同时打到刚恢复的上游，
// 同一台机器上被一起重排的几条也会被几个协程同时认领。现在交给执行器每分钟按批取，一条一条做。
func TestRequeueLeavesExecutionToRunner(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)

	ep := f.endpoint(syncFakeName, true)
	pid := f.product(syncFakeName, ep)
	var sis []*entity.ServiceInstance
	for i := 0; i < 3; i++ {
		sis = append(sis, f.buyActive(pid))
	}
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, ep)
	var ids []int64
	for _, si := range sis { // 欠费暂停：渠道用不了，落成任务，重试用尽转待人工
		f.exec(`UPDATE service_instances SET status = $2, billing_status = 'overdue' WHERE id = $1`, si.Id, repo.ServiceInstanceStatusSuspended)
		o := SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
		if o.TaskID == 0 {
			t.Fatalf("暂停应落任务: %+v", o)
		}
		f.exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = $1`, o.TaskID)
		ids = append(ids, o.TaskID)
	}

	f.exec(`UPDATE provisioner_endpoints SET enabled = true, updated_at = NOW() WHERE id = $1`, ep)
	before := syncFakeCalls[VerbSuspend].Load()
	RequeueRecoveredChannelTasks(ctx)
	time.Sleep(500 * time.Millisecond)
	for _, id := range ids {
		if tk := f.task(id); tk.Status != entity.TaskStatusQueued || anyToMap(tk.Result)["auto_requeued_at"] == nil {
			t.Fatalf("重排后应停在排队、等执行器来取，任务 %d 得到 %s %v", id, tk.Status, tk.Result)
		}
	}
	if n := syncFakeCalls[VerbSuspend].Load() - before; n != 0 {
		t.Fatalf("重排时不应立即调上游，调了 %d 次", n)
	}

	runUntilSettled(f, ids...)
	for _, id := range ids {
		if tk := f.task(id); tk.Status != entity.TaskStatusSucceeded {
			t.Errorf("执行器取走后应执行成功，任务 %d 得到 %s %s", id, tk.Status, tk.LastError)
		}
	}
	if n := syncFakeCalls[VerbSuspend].Load() - before; n != 3 {
		t.Errorf("3 条暂停应各发上游一次，得到 %d 次", n)
	}
}

// runUntilSettled 跑执行器（代替每分钟的 cron），直到这几条任务都不再是排队 / 执行中。
func runUntilSettled(f *chanFixture, ids ...int64) {
	f.t.Helper()
	for i := 0; i < 10; i++ {
		RunProvisionTasks(f.ctx)
		if countOpen(f, ids) == 0 {
			return
		}
	}
	f.t.Fatalf("任务 %v 跑了 10 轮执行器还没结束", ids)
}

func countOpen(f *chanFixture, ids []int64) int64 {
	return f.id(`SELECT COUNT(*) FROM provision_tasks WHERE id = ANY($1) AND status IN ('queued', 'running')`, ids)
}
