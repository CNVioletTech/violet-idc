package service_instance_service

// 不幂等的开通 / 变配发到过上游以后，普通重试不再自动重做（2.6.3.1 A2；反驳型复核撞出来的，复现用例改写成正式测试）。
//
// 通用上游的开通是「下单 + 付款」、转售渠道的变配是「下升配单 + 付款」。这一次已经发出去了、没拿到结果（超时、
// 付款后回读失败），上游可能已经办成了。以前执行器照常按 1/5/15/60 分钟退避重试：重试又下一单、再付一次款
// （E2 只挡了渠道恢复后的自动重排，没挡普通重试）。现在：
//   - 插件留下了查回凭据的（plugin.ProvisionRefError，记进 result.provision_ref）：重试只按凭据查回（plugin.ProvisionResumer），不重新下单；
//   - 没有凭据的：直接转待人工、发运营提醒，管理员到上游核对后再手动重试或关闭。
// 需要真实 PostgreSQL。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"
)

// 开通第 1 次发到上游报错（upstream_called），之后上游恢复：普通重试不能再调一次 Provision。
func TestProvisionSentUpstreamNotRetried(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(idemFakeName)
	idemFakeFail.Store(true)
	t.Cleanup(func() { idemFakeFail.Store(false) })

	before := idemFakeProvisions.Load()
	alerts := moneyAlerts(t, alert.ScenarioProvisionFailed)
	si := f.buy(f.product(idemFakeName, 0))
	id := f.waitTask(si.Id).Id // 第 1 次：已经发到上游（下单 + 付款），回包报错
	tk := f.task(id)
	t.Logf("第 1 次：%s %d/%d result=%v last_error=%q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.Result, tk.LastError)
	if tk.Status != entity.TaskStatusFailed || anyToMap(tk.Result)["upstream_called"] != true {
		t.Fatalf("前置不成立：第 1 次应失败并记下 upstream_called，得到 %s %v", tk.Status, tk.Result)
	}
	if tk.Attempts != tk.MaxAttempts || !strings.Contains(tk.LastError, "上游可能已经办成") {
		t.Errorf("发到过上游的开通失败应直接转待人工（次数拉满、写明要到上游核对），得到 %d/%d %q", tk.Attempts, tk.MaxAttempts, tk.LastError)
	}
	// 开通是异步踢起来执行的：任务行先写成失败、再发提醒，等一下提醒
	for deadline := time.Now().Add(3 * time.Second); moneyAlerts(t, alert.ScenarioProvisionFailed)-alerts < 1 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := moneyAlerts(t, alert.ScenarioProvisionFailed) - alerts; n != 1 {
		t.Errorf("转待人工应发 1 次运营提醒，实际 %v 次", n)
	}

	// 1 分钟后上游正常了：cron 不会再认领它
	idemFakeFail.Store(false)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	RunProvisionTasks(ctx)
	if n := idemFakeProvisions.Load() - before; n != 1 {
		t.Fatalf("第 1 次已经发到上游，不幂等的开通不应被普通重试再下一单：上游开通调了 %d 次", n)
	}

	// 管理员到上游核对过、确认没开出来，手动重试：照常重新开通
	if err := RetryTaskByID(ctx, id, TaskActor{}); err != nil {
		t.Fatal(err)
	}
	if tk = f.waitTask(si.Id); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("管理员手动重试应开通成功，得到 %s %q", tk.Status, tk.LastError)
	}
	if n := idemFakeProvisions.Load() - before; n != 2 {
		t.Fatalf("管理员手动重试应再开通 1 次，一共 %d 次", n)
	}
}

const resumeFakeName = "lcfresumefake"

// resumeFake 开通发到上游后留下上游订单号（ProvisionRefError），重试时按订单号查回（ProvisionResumer）。
type resumeFake struct{}

var (
	resumeFakeFail       atomic.Bool // 打开时 Provision 报错，带上订单号
	resumeFakeResumeFail atomic.Bool // 打开时 ResumeProvision 报待人工
	resumeFakeProvisions atomic.Int64
	resumeFakeResumes    atomic.Int64
	resumeFakeMu         sync.Mutex
	resumeFakeLastRef    map[string]any
)

func (*resumeFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: resumeFakeName, Type: plugin.TypeProvisioner, Title: "测试可查回的上游", Version: "0"}
}
func (*resumeFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	resumeFakeProvisions.Add(1)
	if resumeFakeFail.Load() {
		return nil, &plugin.ProvisionRefError{Ref: map[string]any{"upstream_order_id": 4242}, Err: errors.New("付款后回包超时（测试）")}
	}
	return &plugin.ProvisionResult{ExternalID: "rs-" + req.InstanceNo, Status: "active"}, nil
}
func (*resumeFake) ResumeProvision(_ context.Context, req plugin.ProvisionRequest, ref map[string]any) (*plugin.ProvisionResult, error) {
	resumeFakeResumes.Add(1)
	resumeFakeMu.Lock()
	resumeFakeLastRef = ref
	resumeFakeMu.Unlock()
	if resumeFakeResumeFail.Load() {
		return nil, &plugin.ProvisionRefError{Ref: ref, Err: errors.Join(plugin.ErrNeedsManual, errors.New("上游查不到这一单（测试）"))}
	}
	return &plugin.ProvisionResult{ExternalID: "rs-resumed-" + req.InstanceNo, Status: "active"}, nil
}
func (*resumeFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*resumeFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*resumeFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*resumeFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*resumeFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&resumeFake{}) }

// 插件留下了订单号：第 1 次失败照常退避（没转待人工），重试只按订单号查回，不再调 Provision。
func TestProvisionResumesByUpstreamRef(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(resumeFakeName)
	resumeFakeFail.Store(true)
	t.Cleanup(func() { resumeFakeFail.Store(false); resumeFakeResumeFail.Store(false) })

	prov, res := resumeFakeProvisions.Load(), resumeFakeResumes.Load()
	si := f.buy(f.product(resumeFakeName, 0))
	id := f.waitTask(si.Id).Id
	tk := f.task(id)
	ref := anyToMap(anyToMap(tk.Result)["provision_ref"])
	t.Logf("第 1 次：%s %d/%d result=%v", tk.Status, tk.Attempts, tk.MaxAttempts, tk.Result)
	if tk.Status != entity.TaskStatusFailed || tk.Attempts >= tk.MaxAttempts || anyToInt64(ref["upstream_order_id"]) != 4242 {
		t.Fatalf("留下了订单号的开通失败应照常退避、记下凭据，得到 %s %d/%d %v", tk.Status, tk.Attempts, tk.MaxAttempts, tk.Result)
	}

	resumeFakeFail.Store(false)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	tk = f.task(id)
	if tk.Status != entity.TaskStatusSucceeded || instanceStatus(f.ctx, si.Id) != repo.ServiceInstanceStatusActive {
		t.Fatalf("按订单号查回应开通成功，得到 %s %q", tk.Status, tk.LastError)
	}
	resumeFakeMu.Lock()
	last := resumeFakeLastRef
	resumeFakeMu.Unlock()
	if n, r := resumeFakeProvisions.Load()-prov, resumeFakeResumes.Load()-res; n != 1 || r != 1 || anyToInt64(last["upstream_order_id"]) != 4242 {
		t.Fatalf("重试应只查回 1 次、不重新下单：Provision %d 次、查回 %d 次（凭据 %v）", n, r, last)
	}
	var ext string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT external_id FROM service_instance_hosts WHERE service_instance_id = $1`, si.Id).Scan(&ext)
	if !strings.HasPrefix(ext, "rs-resumed-") {
		t.Fatalf("主机行应记查回来的机器号，得到 %q", ext)
	}
}

// 查回也确认不了（上游查不到这一单）：转待人工；管理员手动重试同样只查回，不重新下单。
func TestProvisionResumeNotFoundGoesManual(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(resumeFakeName)
	resumeFakeFail.Store(true)
	t.Cleanup(func() { resumeFakeFail.Store(false); resumeFakeResumeFail.Store(false) })

	prov := resumeFakeProvisions.Load()
	si := f.buy(f.product(resumeFakeName, 0))
	id := f.waitTask(si.Id).Id
	resumeFakeFail.Store(false)
	resumeFakeResumeFail.Store(true)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	if tk := f.task(id); tk.Status != entity.TaskStatusFailed || tk.Attempts != tk.MaxAttempts {
		t.Fatalf("查回确认不了应转待人工，得到 %s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	}
	if err := RetryTaskByID(ctx, id, TaskActor{}); err != nil {
		t.Fatal(err)
	}
	f.waitTask(si.Id)
	if n := resumeFakeProvisions.Load() - prov; n != 1 {
		t.Fatalf("留下了订单号的开通，手动重试也只查回、不重新下单：Provision 调了 %d 次", n)
	}
}

// 开通执行到一半进程断了（这里用「上游一直不回、认领超过回收阈值」模拟），可能已经在上游下了单：
// 回收时不放回队列重做，直接转待人工并告警（A2，边角 #6）。只被整批认领、还没轮到执行的照旧放回队列。
func TestReclaimedInFlightProvisionGoesManual(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(claimRaceName)
	ep := f.endpoint(claimRaceName, true)
	pid := f.product(claimRaceName, ep)
	crReset()
	f.exec(`UPDATE provisioner_endpoints SET enabled = false WHERE id = $1`, ep)
	a := f.buy(pid)
	b := f.buy(pid)
	f.waitTask(a.Id)
	f.waitTask(b.Id)
	f.exec(`UPDATE provisioner_endpoints SET enabled = true WHERE id = $1`, ep)
	noA, noB := InstanceNoOf(a), InstanceNoOf(b)
	holdA := make(chan struct{})
	crMu.Lock()
	crHold[noA] = holdA // A 这一单发到上游以后一直不回
	crMu.Unlock()
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() - INTERVAL '10 seconds' WHERE service_instance_id = $1 AND verb = 'provision'`, a.Id)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() - INTERVAL '9 seconds' WHERE service_instance_id = $1 AND verb = 'provision'`, b.Id)

	alerts := moneyAlerts(t, alert.ScenarioProvisionFailed)
	done1 := make(chan int, 1)
	go func() { done1 <- RunProvisionTasks(ctx) }() // 第 1 轮：认领 A、B，先做 A（卡在上游）
	crWaitEnter(t, noA, 10*time.Second)
	// A、B 都超过回收阈值：A 已经开始执行（可能已发到上游），B 还没轮到
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - INTERVAL '13 minutes' WHERE service_instance_id = ANY($1) AND verb = 'provision'`,
		[]int64{a.Id, b.Id})
	RunProvisionTasks(ctx) // 回收
	ta, tb := f.latestTask(a.Id, entity.TaskVerbProvision), f.latestTask(b.Id, entity.TaskVerbProvision)
	t.Logf("回收后：A %s %d/%d %q；B %s", ta.Status, ta.Attempts, ta.MaxAttempts, ta.LastError, tb.Status)
	if ta.Status != entity.TaskStatusFailed || ta.Attempts < ta.MaxAttempts || anyToMap(ta.Result)["upstream_called"] != true {
		t.Errorf("执行到一半被回收的开通应转待人工、记 upstream_called，得到 %s %d/%d %v", ta.Status, ta.Attempts, ta.MaxAttempts, ta.Result)
	}
	if n := moneyAlerts(t, alert.ScenarioProvisionFailed) - alerts; n != 1 {
		t.Errorf("A 转待人工应告警 1 次，实际 %v 次", n)
	}
	if tb.Status != entity.TaskStatusQueued && tb.Status != entity.TaskStatusSucceeded {
		t.Errorf("还没轮到执行的 B 应放回队列，得到 %s %q", tb.Status, tb.LastError)
	}
	RunProvisionTasks(ctx) // 认领 B 并开通完
	close(holdA)
	<-done1

	crMu.Lock()
	buysA, buysB := crBuys[noA], crBuys[noB]
	crMu.Unlock()
	if buysA != 1 || buysB != 1 {
		t.Fatalf("A、B 都应只在上游下 1 单，实际 A %d 单、B %d 单", buysA, buysB)
	}
	if ta = f.task(ta.Id); ta.Status != entity.TaskStatusFailed {
		t.Errorf("A 转待人工以后，第 1 轮迟到的结果不应覆盖（认领已失效），得到 %s", ta.Status)
	}
	if st := instanceStatus(ctx, b.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("B 应已开通，status=%d", st)
	}
}
