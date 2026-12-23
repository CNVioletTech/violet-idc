package service_instance_service

// 上游账号正忙时开通任务怎么走（#124 exec-15）：放回队列、不算失败；等着的时候进程重启不会被当成「可能已发到上游」；
// 一直排不到的按失败算，最后要有人知道。渠道是不能安全重试的那种（像老财务），最容易被误转待人工。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/plugin"
)

const queueFakeName = "lcfqueuefake"

// queueFake 上游账号正忙的渠道：busy 打开时先说在等、等到 step 关掉以后报没排到。
type queueFake struct{}

var (
	queueFakeBusy  atomic.Bool
	queueFakeHeld  atomic.Pointer[chan struct{}] // 非空：等它关掉再往下走
	queueFakeCalls atomic.Int64                  // 真发到上游几次
	queueFakeWait  atomic.Int64                  // 收到的 MaxWait
)

func (*queueFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: queueFakeName, Type: plugin.TypeProvisioner, Title: "测试要排队的渠道", Version: "0"}
}
func (*queueFake) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	q := plugin.UpstreamQueueFrom(ctx)
	queueFakeWait.Store(int64(q.MaxWait))
	if held := queueFakeHeld.Load(); held != nil {
		q.OnWait()
		<-*held
		if !q.OnReady() {
			return nil, plugin.ErrUpstreamBusy
		}
	}
	if queueFakeBusy.Load() {
		q.OnWait()
		return nil, plugin.ErrUpstreamBusy
	}
	queueFakeCalls.Add(1)
	return &plugin.ProvisionResult{ExternalID: "queue-" + req.InstanceNo, Status: "active"}, nil
}
func (*queueFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*queueFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*queueFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*queueFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*queueFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&queueFake{}) }

func newQueueFixture(t *testing.T, retry time.Duration) *chanFixture {
	t.Helper()
	f := newLifecycleFixture(t)
	f.enablePlugin(queueFakeName)
	old := taskBusyRetry
	taskBusyRetry = retry
	queueFakeBusy.Store(false)
	queueFakeHeld.Store(nil)
	queueFakeCalls.Store(0)
	t.Cleanup(func() { taskBusyRetry = old; queueFakeBusy.Store(false); queueFakeHeld.Store(nil) })
	return f
}

// waitState 等任务到某个样子。
func (f *chanFixture) waitState(id int64, what string, ok func(*entity.ProvisionTask) bool) *entity.ProvisionTask {
	f.t.Helper()
	var tk *entity.ProvisionTask
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		if tk = f.task(id); ok(tk) {
			return tk
		}
	}
	f.t.Fatalf("10 秒内没等到「%s」：%s %d/%d %q %v", what, tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError, tk.Result)
	return nil
}

// 没排到：回到队列，不加失败次数、不记发过上游；不忙了自己接着开通，不用等人点。
func TestBusyUpstreamKeepsProvisionQueued(t *testing.T) {
	f := newQueueFixture(t, 300*time.Millisecond)
	queueFakeBusy.Store(true)
	si := f.buy(f.product(queueFakeName, 0))
	list, _ := ListTasks(f.ctx, si.Id, 1, 5)
	id := list[0].Id
	tk := f.waitState(id, "放回队列", func(k *entity.ProvisionTask) bool {
		return k.Status == entity.TaskStatusQueued && strings.Contains(k.LastError, "排队中")
	})
	r := anyToMap(tk.Result)
	if tk.Attempts != 0 || r["upstream_called"] != nil || r["exec_token"] != nil || r["upstream_busy_since"] == nil {
		t.Errorf("应不算失败、不记发过上游、记下从什么时候开始排：attempts=%d result=%v", tk.Attempts, tk.Result)
	}
	queueFakeBusy.Store(false)
	tk = f.waitState(id, "自动接着开通", func(k *entity.ProvisionTask) bool { return k.Status == entity.TaskStatusSucceeded })
	if n := queueFakeCalls.Load(); n != 1 {
		t.Errorf("上游应只收到 1 次开通，收到 %d 次", n)
	}
	if tk.LastError != "" {
		t.Errorf("开通成功后不该留着排队的说明: %q", tk.LastError)
	}
	if got := loadInstanceAnyState(f.ctx, si.Id).Status; got != 1 {
		t.Errorf("实例应已开通，状态 %d", got)
	}
}

// 正在等的时候进程重启：回收时放回队列；已经排到、开始发了才断的，照旧转待人工。
func TestRestartWhileWaitingIsNotSentUpstream(t *testing.T) {
	f := newQueueFixture(t, time.Hour)
	held := make(chan struct{})
	queueFakeHeld.Store(&held)
	si := f.buy(f.product(queueFakeName, 0))
	list, _ := ListTasks(f.ctx, si.Id, 1, 5)
	id := list[0].Id
	waiting := func(k *entity.ProvisionTask) bool {
		r := anyToMap(k.Result)
		return k.Status == entity.TaskStatusRunning && r["claim_token"] != nil && r["retry_safe"] != nil && r["exec_token"] == nil
	}
	f.waitState(id, "在等", waiting)
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - interval '13 minutes', next_run_at = NOW() + interval '1 hour' WHERE id = $1`, id)
	reclaimStaleRunning(f.ctx)
	if tk := f.task(id); tk.Status != entity.TaskStatusQueued || tk.Attempts != 0 {
		t.Errorf("等着的时候断掉应放回队列，得到 %s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	}
	close(held) // 原来那次又活过来：任务已经不归它了，不能再发
	time.Sleep(300 * time.Millisecond)
	if n := queueFakeCalls.Load(); n != 0 {
		t.Errorf("任务已被回收，原来那次不该再发到上游，发了 %d 次", n)
	}
	if tk := f.task(id); tk.Status != entity.TaskStatusQueued {
		t.Errorf("任务应还在队列里，得到 %s", tk.Status)
	}
	// 对照：排到以后（exec_token 又记上了）断掉，照旧转待人工
	f.exec(`UPDATE provision_tasks SET status = 'running', locked_by = 'h:1:a', locked_at = NOW() - interval '13 minutes',
	        result = result || jsonb_build_object('claim_token', md5('h:1:a'), 'exec_token', md5('h:1:a')) WHERE id = $1`, id)
	reclaimStaleRunning(f.ctx)
	if tk := f.task(id); tk.Status != entity.TaskStatusFailed || tk.Attempts < tk.MaxAttempts {
		t.Errorf("已经开始发了才断的应转待人工，得到 %s %d/%d", tk.Status, tk.Attempts, tk.MaxAttempts)
	}
}

// 排了 30 分钟还没排到：按失败算次数，用尽转待人工并告警；不写成「可能已经办成」。
func TestBusyTooLongCountsAsFailure(t *testing.T) {
	f := newQueueFixture(t, time.Hour)
	queueFakeBusy.Store(true)
	si := f.buy(f.product(queueFakeName, 0))
	list, _ := ListTasks(f.ctx, si.Id, 1, 5)
	id := list[0].Id
	f.waitState(id, "放回队列", func(k *entity.ProvisionTask) bool { return k.Status == entity.TaskStatusQueued && k.LastError != "" })
	run := func() *entity.ProvisionTask {
		f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
		f.runTaskNow(id)
		return f.task(id)
	}
	if tk := run(); tk.Status != entity.TaskStatusQueued || tk.Attempts != 0 {
		t.Fatalf("没到 30 分钟应继续排，得到 %s %d", tk.Status, tk.Attempts)
	}
	f.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('upstream_busy_since', $2::text) WHERE id = $1`,
		id, time.Now().Add(-31*time.Minute).Format(time.RFC3339))
	tk := run()
	if tk.Status != entity.TaskStatusFailed || tk.Attempts != 1 || anyToMap(tk.Result)["upstream_called"] != nil || strings.Contains(tk.LastError, "可能已经办成") {
		t.Errorf("应算 1 次失败、不记发过上游，得到 %s %d/%d %q %v", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError, tk.Result)
	}
	f.exec(`UPDATE provision_tasks SET attempts = max_attempts - 1 WHERE id = $1`, id)
	before := moneyAlerts(t, "provision_failed")
	if tk = run(); tk.Status != entity.TaskStatusFailed || tk.Attempts != tk.MaxAttempts {
		t.Errorf("用尽应转待人工，得到 %s %d/%d", tk.Status, tk.Attempts, tk.MaxAttempts)
	}
	if n := moneyAlerts(t, "provision_failed") - before; n != 1 {
		t.Errorf("用尽应告警 1 次，告了 %v 次", n)
	}
	// 上游不忙了，人工重试：重新计时，正常开通
	queueFakeBusy.Store(false)
	if _, err := RetryProvision(f.ctx, si, systemActor); err != nil {
		t.Fatal(err)
	}
	tk = f.waitState(id, "人工重试后开通", func(k *entity.ProvisionTask) bool { return k.Status == entity.TaskStatusSucceeded })
	if anyToMap(tk.Result)["upstream_busy_since"] != nil {
		t.Errorf("人工重试应重新计时: %v", tk.Result)
	}
}

// 每分钟的执行器一条一条执行，排队不能久等。
func TestBatchRunnerWaitsShort(t *testing.T) {
	f := newQueueFixture(t, time.Hour)
	queueFakeBusy.Store(true)
	si := f.buy(f.product(queueFakeName, 0))
	list, _ := ListTasks(f.ctx, si.Id, 1, 5)
	f.waitState(list[0].Id, "放回队列", func(k *entity.ProvisionTask) bool { return k.Status == entity.TaskStatusQueued && k.LastError != "" })
	if w := time.Duration(queueFakeWait.Load()); w != 0 {
		t.Errorf("立即执行的用渠道自己的默认等待，得到 %v", w)
	}
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() - interval '30 days' WHERE id = $1`, list[0].Id)
	RunProvisionTasks(f.ctx)
	if w := time.Duration(queueFakeWait.Load()); w != taskBatchQueueWait {
		t.Errorf("执行器那一批最多等 %v，得到 %v", taskBatchQueueWait, w)
	}
}
