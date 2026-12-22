package service_instance_service

// 生命周期同步的统一入口 SyncRemote 与四条防乱序规则（见 lifecycle_sync.go 文件头）。

import (
	"context"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestLifecycleSyncRules(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	f.enablePlugin(chanFakeName)
	syncFakeFail.Store(false)
	t.Cleanup(func() { syncFakeFail.Store(false) })

	ep := f.endpoint(syncFakeName, true)     // 一直可用（靠 syncFakeFail 模拟上游报错）
	epDown := f.endpoint(syncFakeName, true) // 买完机器后停用：渠道用不了
	pid, pidDown := f.product(syncFakeName, ep), f.product(syncFakeName, epDown)
	// 置本地状态；置成暂停时顺带标欠费（这里的暂停都按欠费暂停发，欠费结清了的欠费暂停会按过时作废，R2d）
	setLocal := func(id int64, st int16) {
		f.exec(`UPDATE service_instances SET status = $2::smallint,
		        billing_status = CASE WHEN $2::smallint = 2 THEN 'overdue' ELSE billing_status END WHERE id = $1`, id, st)
	}
	fresh := func(id int64) *entity.ServiceInstance { return loadInstanceAnyState(ctx, id) }
	countTasks := func(siID int64, verb string) int {
		var n int
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1 AND verb = $2`, siID, verb).Scan(&n)
		return n
	}

	a := f.buyActive(pid)
	b := f.buyActive(pid)
	down := make([]*entity.ServiceInstance, 6)
	for i := range down {
		down[i] = f.buyActive(pidDown)
	}
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, epDown)

	// ---- 上游报错：落任务（记下真发到过上游），之后重试成功 ----
	syncFakeFail.Store(true)
	setLocal(a.Id, repo.ServiceInstanceStatusSuspended)
	before := syncFakeCalls[VerbSuspend].Load()
	out := SyncRemote(ctx, fresh(a.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue, Reason: "overdue"})
	if out.Done || out.TaskID == 0 || out.Err == nil {
		t.Fatalf("上游报错应落任务重试: %+v", out)
	}
	tk := f.task(out.TaskID)
	if tk.Status != entity.TaskStatusFailed || tk.Attempts != 1 || anyToMap(tk.Result)["upstream_called"] != true ||
		anyToMap(tk.Request)["trigger"] != TriggerOverdue {
		t.Fatalf("任务应记第 1 次失败、发到过上游、带触发来源: %+v result=%v request=%v", tk, tk.Result, tk.Request)
	}
	syncFakeFail.Store(false)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, out.TaskID)
	f.runTaskNow(out.TaskID)
	if tk = f.task(out.TaskID); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("上游恢复后重试应成功: %s %s", tk.Status, tk.LastError)
	}
	if got := syncFakeCalls[VerbSuspend].Load(); got != before+2 {
		t.Fatalf("当场一次 + 重试一次，Suspend 应调 2 次，得到 %d", got-before)
	}

	// ---- 规则 1：暂停排着队时本地已恢复运行 → 执行前作废，不再停机 ----
	syncFakeFail.Store(true)
	out = SyncRemote(ctx, fresh(a.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
	syncFakeFail.Store(false)
	setLocal(a.Id, repo.ServiceInstanceStatusActive) // 客户付清（不经同步入口，模拟老路径）
	before = syncFakeCalls[VerbSuspend].Load()
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, out.TaskID)
	f.runTaskNow(out.TaskID)
	if tk = f.task(out.TaskID); tk.Status != entity.TaskStatusCancelled || !strings.Contains(tk.LastError, "本地已不是暂停") {
		t.Fatalf("本地已恢复运行，排队的暂停应作废: %s %q", tk.Status, tk.LastError)
	}
	if syncFakeCalls[VerbSuspend].Load() != before {
		t.Fatal("作废的暂停不应再发上游")
	}

	// ---- 规则 2：一直没发出去的暂停 + 之后的解除暂停 → 抵消，两条都不做 ----
	d0 := down[0]
	setLocal(d0.Id, repo.ServiceInstanceStatusSuspended)
	s := SyncRemote(ctx, fresh(d0.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
	if s.TaskID == 0 || !strings.HasPrefix(f.task(s.TaskID).LastError, "开通渠道不可用") {
		t.Fatalf("渠道用不了的暂停应落任务: %+v", s)
	}
	// 同一动作再来一次：复用在办的那条，不新建
	if again := SyncRemote(ctx, fresh(d0.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerAdmin}); again.TaskID != s.TaskID || again.Note != "requeued" {
		t.Fatalf("在办的同一动作应复用: %+v", again)
	}
	waitSettled(f, s.TaskID)
	setLocal(d0.Id, repo.ServiceInstanceStatusActive)
	u := SyncRemote(ctx, fresh(d0.Id), SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerRenew})
	if !u.Done || u.Note != "cancelled_out" || u.TaskID != 0 {
		t.Fatalf("没发出去的暂停 + 解除暂停应抵消: %+v", u)
	}
	if tk = f.task(s.TaskID); tk.Status != entity.TaskStatusCancelled || !strings.Contains(tk.LastError, "抵消") {
		t.Fatalf("被抵消的暂停应作废并写明原因: %s %q", tk.Status, tk.LastError)
	}
	if n := countTasks(d0.Id, VerbUnsuspend); n != 0 {
		t.Fatalf("抵消后不应再有解除暂停任务，得到 %d 条", n)
	}

	// ---- 规则 2：发到过上游的暂停 + 之后的解除暂停 → 旧的作废（取代），解除暂停照常做 ----
	syncFakeFail.Store(true)
	setLocal(b.Id, repo.ServiceInstanceStatusSuspended)
	s = SyncRemote(ctx, fresh(b.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
	syncFakeFail.Store(false)
	setLocal(b.Id, repo.ServiceInstanceStatusActive)
	before = syncFakeCalls[VerbUnsuspend].Load()
	if u = SyncRemote(ctx, fresh(b.Id), SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerRenew}); !u.Done || u.Note == "cancelled_out" {
		t.Fatalf("发到过上游的暂停之后，解除暂停要照常下发: %+v", u)
	}
	if syncFakeCalls[VerbUnsuspend].Load() != before+1 {
		t.Fatal("解除暂停应当场发上游一次")
	}
	if tk = f.task(s.TaskID); tk.Status != entity.TaskStatusCancelled || !strings.Contains(tk.LastError, "取代") {
		t.Fatalf("旧暂停应作废（取代）: %s %q", tk.Status, tk.LastError)
	}

	// ---- 规则 3：变配合并（同一项以新的为准），旧任务作废并写明并入哪条 ----
	d1 := down[1]
	p1 := SyncRemote(ctx, fresh(d1.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"cpu": 2, "bw": 10}})
	p2 := SyncRemote(ctx, fresh(d1.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"memory_gb": 4, "bw": 20}})
	if p1.TaskID == 0 || p2.TaskID == 0 || p2.TaskID == p1.TaskID || p2.Note != "queued" {
		t.Fatalf("第二次变配应排成新任务: %+v %+v", p1, p2)
	}
	if tk = f.task(p1.TaskID); tk.Status != entity.TaskStatusCancelled || anyToInt64(anyToMap(tk.Result)["merged_into"]) != p2.TaskID {
		t.Fatalf("旧变配应作废并记下并入 #%d: %s %v", p2.TaskID, tk.Status, tk.Result)
	}
	specs, _ := anyToMap(f.task(p2.TaskID).Request)["specs"].(map[string]any)
	if anyToInt64(specs["cpu"]) != 2 || anyToInt64(specs["memory_gb"]) != 4 || anyToInt64(specs["bw"]) != 20 {
		t.Fatalf("合并后的规格应是 cpu=2 memory_gb=4 bw=20（同一项以新的为准）: %v", specs)
	}

	// ---- 规则 4：同一台机器有任务在执行时，别的任务不认领 ----
	waitSettled(f, p2.TaskID)
	f.exec(`UPDATE provision_tasks SET status = 'running', locked_at = NOW() WHERE id = $1`, p2.TaskID)
	r := SyncRemote(ctx, fresh(d1.Id), SyncRequest{Verb: VerbRenew, Trigger: TriggerRenew, BillingCycle: "monthly", Periods: 1})
	if r.TaskID == 0 {
		t.Fatalf("续费同步应排队: %+v", r)
	}
	waitSettled(f, r.TaskID)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, r.TaskID)
	if claimTask(ctx, r.TaskID) != nil {
		t.Fatal("同一台机器有任务在执行时不应认领第二条")
	}
	f.exec(`UPDATE provision_tasks SET status = 'failed' WHERE id = $1`, p2.TaskID)
	if got := claimTask(ctx, r.TaskID); got == nil {
		t.Fatal("执行中的任务结束后应能认领")
	} else {
		executeTask(ctx, got)
	}

	// ---- 本来就不用做的不算失败：没开暂停透传的转售渠道暂停、不需要续费同步的渠道 ----
	epNoFwd := f.endpoint(syncFakeName, true)
	f.exec(`UPDATE provisioner_endpoints SET config = '{"forward":"0"}'::jsonb WHERE id = $1`, epNoFwd)
	nf := f.buyActive(f.product(syncFakeName, epNoFwd))
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, epNoFwd)
	setLocal(nf.Id, repo.ServiceInstanceStatusSuspended)
	if o := SyncRemote(ctx, fresh(nf.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue}); !o.Done || o.TaskID != 0 {
		t.Fatalf("不转发暂停的渠道停用时，暂停本来不用做: %+v", o)
	}
	epChan := f.endpoint(chanFakeName, true)
	pve := f.buyActive(f.product(chanFakeName, epChan))
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, epChan)
	if o := SyncRemote(ctx, fresh(pve.Id), SyncRequest{Verb: VerbRenew, Trigger: TriggerRenew, BillingCycle: "monthly"}); !o.Done || o.TaskID != 0 {
		t.Fatalf("不需要续费同步的渠道停用时，续费同步本来不用做: %+v", o)
	}
	if o := SyncRemote(ctx, fresh(pve.Id), SyncRequest{Verb: VerbTerminate, Trigger: TriggerCustomer}); o.Done || o.TaskID == 0 {
		t.Fatalf("同一渠道的退订仍要落任务（它确实需要上游）: %+v", o)
	}

	// ---- 用尽告警：只告警一次；同一接入点同一原因 1 小时内合并 ----
	alerts := moneyAlerts(t, alert.ScenarioRemoteSyncFailed)
	for i, d := range []*entity.ServiceInstance{down[2], down[3]} {
		setLocal(d.Id, repo.ServiceInstanceStatusSuspended)
		cur := moneyAlerts(t, alert.ScenarioRemoteSyncFailed)
		o := SyncRemote(ctx, fresh(d.Id), SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue})
		if moneyAlerts(t, alert.ScenarioRemoteSyncFailed) != cur {
			t.Fatal("暂停第一次失败不应告警（用尽才报）")
		}
		f.exec(`UPDATE provision_tasks SET attempts = max_attempts - 1, next_run_at = NOW() WHERE id = $1`, o.TaskID)
		f.runTaskNow(o.TaskID)
		if tk = f.task(o.TaskID); tk.Attempts != tk.MaxAttempts || time.Time(tk.FinishedAt).IsZero() {
			t.Fatalf("应用尽转待人工: %+v", tk)
		}
		if got := moneyAlerts(t, alert.ScenarioRemoteSyncFailed); got != alerts+1 {
			t.Fatalf("第 %d 台用尽后告警应共 1 条（同一接入点同一原因合并），得到 %v", i+1, got-alerts)
		}
	}

	// ---- 后台操作的 notice；客户端的 sync_pending ----
	d4 := down[4]
	nctx, slot := WithSyncNotice(ctx)
	if _, rc := Get().AdminSuspendServiceInstance(nctx, app.NewContext(0), &service_instance.AdminActionServiceInstanceReq{Id: d4.Id}); rc != code.Success {
		t.Fatalf("后台暂停: %d", rc)
	}
	n := slot.Notice()
	if n == nil || n.RemoteSync != "retrying" || n.TaskID == 0 || n.Verb != VerbSuspend || !strings.HasPrefix(n.Reason, "开通渠道不可用") {
		t.Fatalf("上游没同步上时后台操作应带 notice: %+v", n)
	}
	nctx2, slot2 := WithSyncNotice(ctx)
	if _, rc := Get().AdminSuspendServiceInstance(nctx2, app.NewContext(0), &service_instance.AdminActionServiceInstanceReq{Id: b.Id}); rc != code.Success {
		t.Fatalf("后台暂停: %d", rc)
	}
	if slot2.Notice() != nil {
		t.Fatalf("上游当场同步成功时不应带 notice: %+v", slot2.Notice())
	}
	d5 := down[5]
	setLocal(d5.Id, repo.ServiceInstanceStatusSuspended)
	f.exec(`UPDATE service_instances SET status = 1 WHERE id = $1`, d5.Id)
	SyncRemote(ctx, fresh(d5.Id), SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerRenew})
	if sp := SyncPendingOf(ctx, d5.Id); sp == nil || sp.Verb != VerbUnsuspend {
		t.Fatalf("有在办的解除暂停时客户端应看到 sync_pending: %+v", sp)
	}
	if sp := SyncPendingOf(ctx, a.Id); sp != nil {
		t.Fatalf("没有在办的解除暂停 / 变配时不应有 sync_pending: %+v", sp)
	}
	// 客户端实例列表每项也带 sync_pending（2.6.0.0，客户控制台接「同步中」标记）：整页一次查，口径同详情
	if many := SyncPendingOfMany(ctx, []int64{d5.Id, a.Id}); many[d5.Id] == nil || many[d5.Id].Verb != VerbUnsuspend || many[a.Id] != nil {
		t.Fatalf("批量查询应与详情一致: %+v", many)
	}
	lw := WithProductLines(ctx, &service_instance.ListServiceInstanceResp{
		List: []*service_instance.ServiceInstanceInfo{{Id: d5.Id}, {Id: a.Id}}, Count: 2})
	if len(lw.List) != 2 || lw.List[0].SyncPending == nil || lw.List[0].SyncPending.VerbLabel != "解除暂停" || lw.List[1].SyncPending != nil {
		t.Fatalf("客户端实例列表的 sync_pending 不对: %+v / %+v", lw.List[0].SyncPending, lw.List[1].SyncPending)
	}

	// ---- 退订：重试约 24 小时、主机行标终止失败、在办的不重复建；渠道恢复后成功并复位 ----
	pv := fresh(pve.Id)
	term := f.latestTask(pv.Id, VerbTerminate)
	if term.MaxAttempts != taskTerminateMaxAttempts {
		t.Fatalf("退订应重试 %d 次（约 24 小时），得到 %d", taskTerminateMaxAttempts, term.MaxAttempts)
	}
	if h := GetHost(ctx, pv.Id); h == nil || h.ProvisionStatus != entity.ProvisionStatusTerminateFailed {
		t.Fatalf("退订失败主机行应标 terminate_failed: %+v", h)
	}
	if o := SyncRemote(ctx, pv, SyncRequest{Verb: VerbTerminate, Trigger: TriggerRefund}); o.TaskID != term.Id {
		t.Fatalf("在办的退订不应重复建: %+v", o)
	}
	waitSettled(f, term.Id)
	f.exec(`UPDATE provisioner_endpoints SET enabled = true, updated_at = NOW() WHERE id = $1`, epChan)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, term.Id)
	f.runTaskNow(term.Id)
	if tk = f.task(term.Id); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("渠道恢复后退订应成功: %s %s", tk.Status, tk.LastError)
	}
	if h := GetHost(ctx, pv.Id); h == nil || h.ProvisionStatus != entity.ProvisionStatusNone {
		t.Fatalf("退订成功后主机行应复位: %+v", h)
	}
	var flagged bool
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE((extra->>'terminate_failed')::boolean, false) FROM service_instances WHERE id = $1`, pv.Id).Scan(&flagged)
	if flagged {
		t.Fatal("退订成功后应清掉 terminate_failed 标记")
	}
}

// waitSettled 等后台 kick 的那一次执行结束（不再是 queued / running）。
func waitSettled(f *chanFixture, id int64) {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var st string
		_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT status FROM provision_tasks WHERE id = $1`, id).Scan(&st)
		if st != entity.TaskStatusQueued && st != entity.TaskStatusRunning {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	f.t.Fatalf("任务 %d 10 秒内没跑完", id)
}
