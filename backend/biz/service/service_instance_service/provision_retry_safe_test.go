package service_instance_service

// 开通 / 变配「发到过上游、没拿到结果」以后怎么办（2.6.3.1 第二轮复核 R2e、R2f、R2g、R2h）。
//
//   R2e 升级那一刻还在退避重试里的老任务（升级前失败过、老版本不记有没有发到上游）：新版本的普通重试照样重做，
//       又下一单。现在不能安全重试的渠道不再自动重做，直接转待人工。
//   R2f 升级那一刻老进程正在执行的任务（老进程认领的，没有新版本的认领记号）：回收时以前放回队列重做，又下一单。
//       现在按「可能执行到一半」转待人工。新版本认领了、还没开始执行的照旧放回队列。
//   R2g 当场变配途中进程死掉（占位任务一直是「执行中」）：回收时以前放回队列，变配再发一次（转售渠道是再下一张
//       升配单、再付一次款）。现在占位任务落库时就记下「已开始执行」，回收时转待人工。
//   R2h A2 不再一刀切：渠道声明了「开通 / 变配能安全重试」（plugin.RetrySafety，按实例编号查到就复用、变配是设绝对值）
//       的，照旧按退避自动重试；没声明的才转待人工。
// 需要真实 PostgreSQL。

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/plugin"
)

// R2e：升级前第 1 次失败、在退避里等重试的老开通任务（没有 upstream_tracked）：不能安全重试的渠道不再自动重做。
func TestLegacyBackoffProvisionGoesManual(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(idemFakeName)
	idemFakeFail.Store(true)
	t.Cleanup(func() { idemFakeFail.Store(false) })
	si := f.buy(f.product(idemFakeName, 0))
	id := f.waitTask(si.Id).Id
	// 改成老版本留下的样子：第 1 次发到上游超时，老版本不记标记，按 1 分钟退避等着重试
	f.exec(`UPDATE provision_tasks SET status = 'failed', attempts = 1, finished_at = NULL, next_run_at = NOW(),
	        last_error = 'upstream 回读实例失败: timeout', result = '{}'::jsonb WHERE id = $1`, id)
	idemFakeFail.Store(false)
	before := idemFakeProvisions.Load()
	f.runTaskNow(id) // 升级后执行器第一轮认领到它（直接认领这一条，免得测试库里别的到期任务占满一批）
	tk := f.task(id)
	n := idemFakeProvisions.Load() - before
	t.Logf("升级后第一轮：%s attempts=%d/%d last_error=%q，上游开通又调了 %d 次", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError, n)
	if n != 0 {
		t.Fatalf("升级前失败过（发没发到上游不知道）的开通，升级后普通重试又下了一单")
	}
	if tk.Status != entity.TaskStatusFailed || tk.Attempts < tk.MaxAttempts || !strings.Contains(tk.LastError, "升级前") {
		t.Errorf("应直接转待人工并写明原因，得到 %s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	}
}

// R2f：升级那一刻老进程正在执行的开通（没有新版本的认领记号）：回收时转待人工，不放回队列重做。
func TestLegacyRunningProvisionReclaimedGoesManual(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(idemFakeName)
	idemFakeFail.Store(true)
	t.Cleanup(func() { idemFakeFail.Store(false) })
	si := f.buy(f.product(idemFakeName, 0))
	id := f.waitTask(si.Id).Id
	f.exec(`UPDATE provision_tasks SET status = 'running', attempts = 0, finished_at = NULL, last_error = '',
	        locked_by = 'old-host:1234:abcd', locked_at = NOW() - interval '13 minutes', next_run_at = NOW() - interval '13 minutes',
	        result = '{}'::jsonb WHERE id = $1`, id)
	idemFakeFail.Store(false)
	before := idemFakeProvisions.Load()
	reclaimStaleRunning(f.ctx) // 执行器每一轮顺带回收
	f.runAgainIfClaimable(id)  // 下一轮
	tk := f.task(id)
	n := idemFakeProvisions.Load() - before
	t.Logf("回收以后：%s attempts=%d/%d last_error=%q，上游开通又调了 %d 次", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError, n)
	if n != 0 || tk.Status != entity.TaskStatusFailed || tk.Attempts < tk.MaxAttempts {
		t.Fatalf("老进程执行到一半的开通应转待人工、不再下单：%s %d/%d，上游开通又调了 %d 次", tk.Status, tk.Attempts, tk.MaxAttempts, n)
	}
}

// R2g：当场变配途中进程死掉（占位任务一直是「执行中」）：回收时转待人工，变配不再发一次。
func TestInlineChangePlanInterruptedGoesManual(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))
	plan, err := planSync(f.ctx, si, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"cpu": 4}}, true)
	if err != nil || plan.taskID == 0 || !plan.inline {
		t.Fatalf("前置不成立：应落当场变配的占位任务，得到 %+v %v", plan, err)
	}
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - interval '13 minutes' WHERE id = $1`, plan.taskID)
	before := syncFakeCalls[VerbChangePlan].Load()
	reclaimStaleRunning(f.ctx)
	f.runAgainIfClaimable(plan.taskID)
	tk := f.task(plan.taskID)
	n := syncFakeCalls[VerbChangePlan].Load() - before
	t.Logf("回收以后：%s attempts=%d/%d last_error=%q，上游变配又调了 %d 次", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError, n)
	if n != 0 || tk.Status != entity.TaskStatusFailed || tk.Attempts < tk.MaxAttempts {
		t.Fatalf("当场变配途中断掉应转待人工、不再发变配：%s %d/%d，上游变配又调了 %d 次", tk.Status, tk.Attempts, tk.MaxAttempts, n)
	}
}

const safeFakeName = "lcfsafefake"

// safeFake 能安全重试的渠道（像 PVE：开通按实例编号查到就复用，变配设绝对值）；safeFakeFail 打开时上游报错（已发出去）。
type safeFake struct{}

var (
	safeFakeFail       atomic.Bool
	safeFakeProvisions atomic.Int64
	safeFakeChanges    atomic.Int64
)

func (*safeFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: safeFakeName, Type: plugin.TypeProvisioner, Title: "测试可安全重试的渠道", Version: "0"}
}
func (*safeFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	safeFakeProvisions.Add(1)
	if safeFakeFail.Load() {
		return nil, errors.New("上游超时（测试）")
	}
	return &plugin.ProvisionResult{ExternalID: "safe-" + req.InstanceNo, Status: "active"}, nil
}
func (*safeFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*safeFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*safeFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*safeFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	safeFakeChanges.Add(1)
	if safeFakeFail.Load() {
		return errors.New("上游超时（测试）")
	}
	return nil
}
func (*safeFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (*safeFake) ProvisionRetrySafe() bool  { return true }
func (*safeFake) ChangePlanRetrySafe() bool { return true }

func init() { plugin.Register(&safeFake{}) }

// R2h：能安全重试的渠道，开通发到上游失败照旧按退避自动重试（不转待人工），重试成功。
func TestRetrySafeProvisionKeepsAutoRetry(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(safeFakeName)
	safeFakeFail.Store(true)
	t.Cleanup(func() { safeFakeFail.Store(false) })
	before := safeFakeProvisions.Load()
	si := f.buy(f.product(safeFakeName, 0))
	id := f.waitTask(si.Id).Id
	tk := f.task(id)
	t.Logf("第 1 次：%s %d/%d last_error=%q result=%v", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError, tk.Result)
	if tk.Status != entity.TaskStatusFailed || tk.Attempts != 1 || strings.Contains(tk.LastError, "上游可能已经办成") {
		t.Fatalf("能安全重试的渠道发到上游失败应照常退避（第 1 次、不转待人工），得到 %s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	}
	safeFakeFail.Store(false)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	tk = f.task(id)
	if tk.Status != entity.TaskStatusSucceeded || safeFakeProvisions.Load()-before != 2 {
		t.Fatalf("自动重试应开通成功（一共调 2 次），得到 %s，调了 %d 次", tk.Status, safeFakeProvisions.Load()-before)
	}
}

// R2h：能安全重试的渠道，执行到一半断掉的开通回收时照旧放回队列；升级前失败过的老任务照旧自动重试。
func TestRetrySafeProvisionReclaimAndLegacyRetry(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(safeFakeName)
	safeFakeFail.Store(true)
	t.Cleanup(func() { safeFakeFail.Store(false) })
	si := f.buy(f.product(safeFakeName, 0))
	id := f.waitTask(si.Id).Id
	safeFakeFail.Store(false)

	// 新版本认领、开始执行以后进程死了（记了这次的执行令牌）
	f.exec(`UPDATE provision_tasks SET status = 'running', locked_by = 'host-x:1:aa', locked_at = NOW() - interval '13 minutes',
	        result = COALESCE(result, '{}'::jsonb) || jsonb_build_object('exec_token', md5('host-x:1:aa'), 'claim_token', md5('host-x:1:aa'))
	        WHERE id = $1`, id)
	reclaimStaleRunning(f.ctx)
	tk := f.task(id)
	t.Logf("回收以后：%s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	if tk.Status != entity.TaskStatusQueued {
		t.Errorf("能安全重试的渠道执行到一半断掉，回收时应放回队列，得到 %s %q", tk.Status, tk.LastError)
	}

	// 升级前失败过的老任务（没有 upstream_tracked）：照旧自动重试
	f.exec(`UPDATE provision_tasks SET status = 'failed', attempts = 1, finished_at = NULL, next_run_at = NOW(), locked_by = '',
	        last_error = 'timeout', result = '{}'::jsonb WHERE id = $1`, id)
	before := safeFakeProvisions.Load()
	f.runTaskNow(id)
	tk = f.task(id)
	t.Logf("老任务重试：%s，上游开通调了 %d 次", tk.Status, safeFakeProvisions.Load()-before)
	if tk.Status != entity.TaskStatusSucceeded || safeFakeProvisions.Load()-before != 1 {
		t.Errorf("能安全重试的渠道，升级前失败过的老任务应照旧自动重试成功，得到 %s %q", tk.Status, tk.LastError)
	}
}

// R2h：能安全重试的渠道，当场变配发到上游失败照旧落 1 分钟后的普通重试，不转待人工；进程死在途中的占位也放回队列。
func TestRetrySafeInlineChangePlanKeepsAutoRetry(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(safeFakeName)
	safeFakeFail.Store(false)
	si := f.buyActive(f.product(safeFakeName, 0))
	safeFakeFail.Store(true)
	t.Cleanup(func() { safeFakeFail.Store(false) })
	out := SyncRemote(f.ctx, si, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"cpu": 4}})
	if out.TaskID == 0 {
		t.Fatalf("前置不成立：当场变配失败应落任务，得到 %+v", out)
	}
	tk := f.task(out.TaskID)
	t.Logf("当场变配失败：%s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	if tk.Status != entity.TaskStatusFailed || tk.Attempts != 1 || strings.Contains(tk.LastError, "上游可能已经办成") {
		t.Errorf("能安全重试的渠道当场变配失败应落普通重试（第 1 次），得到 %s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	}

	safeFakeFail.Store(false)
	f.exec(`UPDATE provision_tasks SET status = 'cancelled', finished_at = NOW() WHERE id = $1`, out.TaskID)
	plan, err := planSync(f.ctx, si, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"cpu": 8}}, true)
	if err != nil || plan.taskID == 0 {
		t.Fatalf("前置不成立：应落当场变配的占位任务，得到 %+v %v", plan, err)
	}
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - interval '13 minutes' WHERE id = $1`, plan.taskID)
	reclaimStaleRunning(f.ctx)
	if tk = f.task(plan.taskID); tk.Status != entity.TaskStatusQueued {
		t.Errorf("能安全重试的渠道当场变配途中断掉，回收时应放回队列，得到 %s %q", tk.Status, tk.LastError)
	}
}

// runAgainIfClaimable 回收以后，任务还能被认领（放回队列 / 还在退避）就当下一轮执行器认领到它、执行一次。
func (f *chanFixture) runAgainIfClaimable(id int64) {
	f.t.Helper()
	tk := f.task(id)
	if tk.Status == entity.TaskStatusQueued || (tk.Status == entity.TaskStatusFailed && tk.Attempts < tk.MaxAttempts) {
		f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
		f.runTaskNow(id)
	}
}
