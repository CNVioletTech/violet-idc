package service_instance_service

// 渠道恢复后的自动重排按动作幂等不幂等区分（2.6.3.1 E1 + E2）。
//
// 以前：
//   - 开通任务失败从不记「已发到上游」（只给五个生命周期动作记）。通用上游的开通是「下单 + 付款」，不幂等：
//     前几次上游超时（其实可能已经开出来了）、后来渠道停用、最后一次失败记成「开通渠道不可用」转待人工，
//     渠道恢复后被自动重排，再去上游下一单（E2）；
//   - 反过来，所有发到过上游的任务一律不自动重排，幂等的「解除暂停」（在上游只是置状态）也被排除，
//     客户付了钱的机器要等管理员手动重试才解封（E1）。
// 现在：开通发到过上游也记 upstream_called；自动重排只对不幂等的（还没进入轮询的开通、变配）要求没发到过上游，
// 暂停、解除暂停、退订、轮询中的开通（只查进度）照排。

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const idemFakeName = "lcfidemfake"

// idemFake 模拟通用上游：开通是「下单 + 付款」；idemFakeFail 打开时开通报错（上游超时，其实可能已经开出来了）。
type idemFake struct{}

var (
	idemFakeFail       atomic.Bool
	idemFakeProvisions atomic.Int64
)

func (*idemFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: idemFakeName, Type: plugin.TypeProvisioner, Title: "测试通用上游", Version: "0"}
}
func (*idemFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	idemFakeProvisions.Add(1)
	if idemFakeFail.Load() {
		return nil, errors.New("上游下单超时（测试）")
	}
	return &plugin.ProvisionResult{ExternalID: "idem-" + req.InstanceNo, Status: "active"}, nil
}
func (*idemFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*idemFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*idemFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*idemFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*idemFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&idemFake{}) }

// toManual 重试用尽转待人工（省掉 1.5 小时的退避）。
func (f *chanFixture) toManual(id int64) {
	f.exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = $1`, id)
}

// E2：开通第一次发到上游报错（上游可能已经开出来了），之后渠道停用、转待人工；渠道恢复后不能自动重排再下一单。
func TestRequeueSkipsProvisionSentUpstream(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(idemFakeName)
	idemFakeFail.Store(true)
	t.Cleanup(func() { idemFakeFail.Store(false) })

	si := f.buy(f.product(idemFakeName, 0))
	id := f.waitTask(si.Id).Id // 第 1 次：发到上游，上游超时
	if tk := f.task(id); tk.Status != entity.TaskStatusFailed || tk.Attempts != tk.MaxAttempts {
		t.Fatalf("前置条件：第 1 次开通发到上游失败，应直接转待人工（A2），得到 %s %d/%d", tk.Status, tk.Attempts, tk.MaxAttempts)
	}
	// 渠道停用，管理员手动重试（result 里的 upstream_called 留着）：重试是「开通渠道不可用」，一次都没发出去
	if err := globals.PluginManager.SetEnabled(ctx, idemFakeName, false); err != nil {
		t.Fatal(err)
	}
	if err := RetryTaskByID(ctx, id, TaskActor{}); err != nil {
		t.Fatal(err)
	}
	f.waitTask(si.Id)
	f.toManual(id)
	tk := f.task(id)
	t.Logf("转待人工的开通任务：last_error=%q result=%v", tk.LastError, tk.Result)
	if !strings.HasPrefix(tk.LastError, "开通渠道不可用") {
		t.Fatalf("前置条件：最后一次失败应是渠道不可用，得到 %q", tk.LastError)
	}

	// 渠道恢复（上游这时也正常了）
	if err := globals.PluginManager.SetEnabled(ctx, idemFakeName, true); err != nil {
		t.Fatal(err)
	}
	idemFakeFail.Store(false)
	provisions := idemFakeProvisions.Load()
	RequeueRecoveredChannelTasks(ctx)
	RunProvisionTasks(ctx)
	tk = f.task(id)
	if anyToMap(tk.Result)["upstream_called"] != true {
		t.Errorf("第 1 次开通已经发到上游，任务应记下 upstream_called，得到 %v", tk.Result)
	}
	if tk.Status != entity.TaskStatusFailed || anyToMap(tk.Result)["auto_requeued_at"] != nil {
		t.Errorf("发到过上游的开通不应自动重排（通用上游会再下一单），得到 %s %v", tk.Status, tk.Result)
	}
	if n := idemFakeProvisions.Load() - provisions; n != 0 {
		t.Errorf("渠道恢复后不应再去上游开通，实际调了 %d 次", n)
	}
}

// E1：解除暂停发到过上游（上游报错），之后渠道停用、转待人工；渠道恢复后照样自动重排——解除暂停在上游是幂等的。
func TestRequeueUnsuspendSentUpstream(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	t.Cleanup(func() { syncFakeFail.Store(false) })
	ep := f.endpoint(syncFakeName, true)
	si := f.buyActive(f.product(syncFakeName, ep))

	// 客户结清欠费、本地恢复运行，当场去上游解除暂停：上游报错，落成重试任务（记下 upstream_called）
	syncFakeFail.Store(true)
	o := SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerOverduePaid})
	syncFakeFail.Store(false)
	if o.TaskID == 0 {
		t.Fatalf("解除暂停失败应落任务: %+v", o)
	}
	// 之后接入点停用：重试是「开通渠道不可用」，用尽转待人工
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, ep)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, o.TaskID)
	f.runTaskNow(o.TaskID)
	f.toManual(o.TaskID)
	if tk := f.task(o.TaskID); !strings.HasPrefix(tk.LastError, "开通渠道不可用") || anyToMap(tk.Result)["upstream_called"] != true {
		t.Fatalf("前置条件：发到过上游、最后一次失败是渠道不可用，得到 %q %v", tk.LastError, tk.Result)
	}

	f.exec(`UPDATE provisioner_endpoints SET enabled = true, updated_at = NOW() WHERE id = $1`, ep)
	RequeueRecoveredChannelTasks(ctx)
	tk := f.task(o.TaskID)
	if anyToMap(tk.Result)["auto_requeued_at"] == nil {
		t.Fatalf("解除暂停在上游是幂等的，发到过上游也应自动重排，得到 %s %v", tk.Status, tk.Result)
	}
	runUntilSettled(f, o.TaskID)
	if tk = f.task(o.TaskID); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("重排后应解除暂停成功，得到 %s %s", tk.Status, tk.LastError)
	}
	if st := instanceStatus(ctx, si.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("实例应保持运行中，status=%d", st)
	}
}

// 轮询中的开通只查进度、不重新下单：发到过上游（之前查进度时上游报过错）也照样自动重排。
func TestRequeuePollingProvisionSentUpstream(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(pollFakeName)
	pollFakeDone.Store(false)

	si := f.buy(f.product(pollFakeName, 0))
	id := f.waitTask(si.Id).Id
	if tk := f.task(id); tk.Status != entity.TaskStatusPolling {
		t.Fatalf("应进入轮询: %s", tk.Status)
	}
	provisions := pollFakeProvisions.Load()
	if err := globals.PluginManager.SetEnabled(ctx, pollFakeName, false); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	f.toManual(id)
	// 之前某一次查进度时上游报过错：记着 upstream_called
	f.exec(`UPDATE provision_tasks SET result = result || '{"upstream_called": true}'::jsonb WHERE id = $1`, id)

	if err := globals.PluginManager.SetEnabled(ctx, pollFakeName, true); err != nil {
		t.Fatal(err)
	}
	pollFakeDone.Store(true)
	RequeueRecoveredChannelTasks(ctx)
	if tk := f.task(id); anyToMap(tk.Result)["auto_requeued_at"] == nil {
		t.Fatalf("轮询中的开通只查进度，应自动重排，得到 %s %v", tk.Status, tk.Result)
	}
	runUntilSettled(f, id)
	if tk := f.task(id); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("重排后应查到就绪并成功: %s %s", tk.Status, tk.LastError)
	}
	if got := pollFakeProvisions.Load(); got != provisions {
		t.Fatalf("重排后只应查进度，不应重新开通：Provision 调用 %d→%d", provisions, got)
	}
}
