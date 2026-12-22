package service_instance_service

// 任务执行到上限边缘时，结果照样写得回去（2.6.3.1 E7）。
//
// executeTask 给一条任务 10 分钟（taskExecTimeout）。以前调完上游以后的写库也用这个 ctx：上游慢、正好在
// 10 分钟边上回来（开通成功、或者超时报错），写主机行、激活实例、记成功 / 失败全都因为 ctx 已过期写不进去，
// 任务停在「执行中」，12 分钟后被执行器当成进程死了放回队列再做一遍——通用上游的开通是「下单 + 付款」，
// 再做一遍就在上游多开一台；一直慢的话每 12 分钟重来一次，失败次数也不加、不告警。
// 现在调完上游以后的写库用独立的短 ctx（不跟执行上限一起到点）。
//
// 测试把执行上限调成 1.5 秒，假渠道一直等到 ctx 到点才回（开通：回成功；暂停：回超时错误）。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const edgeFakeName = "lcfedgefake"

var (
	edgeFakeSlow       atomic.Bool // 打开时：开通、暂停都一直等到 ctx 到点才回
	edgeFakeProvisions atomic.Int64
	edgeFakeSuspends   atomic.Int64
)

type edgeFake struct{}

func (*edgeFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: edgeFakeName, Type: plugin.TypeProvisioner, Title: "测试慢上游", Version: "0"}
}

// Provision 上游慢：一直到执行上限到点才回，回的是成功（上游其实已经开出来了）。
func (*edgeFake) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	edgeFakeProvisions.Add(1)
	if edgeFakeSlow.Load() {
		<-ctx.Done()
	}
	return &plugin.ProvisionResult{ExternalID: "edge-" + req.InstanceNo, Status: "active",
		AccessInfo: map[string]any{plugin.AccessMainIP: "203.0.113.30"}}, nil
}

// Suspend 上游慢：一直到执行上限到点，按超时报错。
func (*edgeFake) Suspend(ctx context.Context, _ plugin.ResourceRef, _ string) error {
	edgeFakeSuspends.Add(1)
	if edgeFakeSlow.Load() {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}
func (*edgeFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*edgeFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*edgeFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*edgeFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&edgeFake{}) }

// shortExecTimeout 把任务执行上限临时调成 d，测试结束还原。
func shortExecTimeout(t *testing.T, d time.Duration) {
	old := taskExecTimeout
	taskExecTimeout = d
	t.Cleanup(func() { taskExecTimeout = old })
}

// 开通：上游在执行上限边上回了成功。主机行、实例激活、任务成功都要写进去，不能停在「执行中」等着被回收重开。
func TestProvisionAtExecDeadlineStillWritesBack(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(edgeFakeName)
	edgeFakeSlow.Store(true)
	t.Cleanup(func() { edgeFakeSlow.Store(false) })
	shortExecTimeout(t, 1500*time.Millisecond)

	before := edgeFakeProvisions.Load()
	si := f.buy(f.product(edgeFakeName, 0)) // 入队后立即在后台执行
	tk := f.waitTask(si.Id)
	var ext, provStatus string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(external_id, ''), COALESCE(provision_status, '') FROM service_instance_hosts WHERE service_instance_id = $1`, si.Id).Scan(&ext, &provStatus)
	st := instanceStatus(ctx, si.Id)
	t.Logf("开通任务 %s（%s），实例 status=%d，主机行 external_id=%q provision_status=%q，上游开通调了 %d 次",
		tk.Status, tk.LastError, st, ext, provStatus, edgeFakeProvisions.Load()-before)
	if tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("上游已经开出来了，任务应记成功，得到 %s %s", tk.Status, tk.LastError)
	}
	if st != repo.ServiceInstanceStatusActive || ext == "" {
		t.Fatalf("实例应激活、主机行应记下上游机器号：status=%d external_id=%q", st, ext)
	}
	RunProvisionTasks(ctx) // 执行器再来一轮：没有要重做的
	if n := edgeFakeProvisions.Load() - before; n != 1 {
		t.Fatalf("上游开通只应调 1 次，实际 %d 次", n)
	}
}

// 生命周期动作：上游在执行上限边上超时报错。失败要记进任务（次数 +1、按退避重试），不能停在「执行中」。
func TestLifecycleTaskAtExecDeadlineRecordsFailure(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(edgeFakeName)
	edgeFakeSlow.Store(false)
	si := f.buyActive(f.product(edgeFakeName, 0))
	f.exec(`UPDATE service_instances SET status = $2 WHERE id = $1`, si.Id, repo.ServiceInstanceStatusSuspended)
	id := f.id(`INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, attempts, max_attempts, next_run_at, request)
		VALUES ($1, $2, 'suspend', 'queued', 0, 5, NOW(), '{"trigger": "admin", "reason": "测试"}'::jsonb) RETURNING id`, si.Id, f.tenant)

	edgeFakeSlow.Store(true)
	t.Cleanup(func() { edgeFakeSlow.Store(false) })
	shortExecTimeout(t, 1500*time.Millisecond)
	f.runTaskNow(id)

	tk := f.task(id)
	t.Logf("暂停任务 %s，attempts=%d，last_error=%q，result=%v", tk.Status, tk.Attempts, tk.LastError, tk.Result)
	if tk.Status != entity.TaskStatusFailed || tk.Attempts != 1 {
		t.Fatalf("上游超时应记成第 1 次失败、按退避重试，得到 %s attempts=%d", tk.Status, tk.Attempts)
	}
	if anyToMap(tk.Result)["upstream_called"] != true {
		t.Fatalf("超时的那一次已经发到上游，应记下 upstream_called，得到 %v", tk.Result)
	}
}
