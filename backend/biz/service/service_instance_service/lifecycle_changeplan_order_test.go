package service_instance_service

// 变配乱序（复查 S1，复查人的复现测试改写）：变配 A 正在执行（上游慢）时来了变配 B，B 只能排队；
// A 这次失败、按退避重试，在 B 之后执行——以前会把上游改回 A 的旧规格，本地却是 B 的规格。
// 现在：B 排队时把正在执行的 A 的规格也并进来；A 重试执行前发现有更新的 B，作废自己。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/plugin"
)

const rvFakeName = "rvreviewfake"

// rvFake 变配可以「卡住」等测试给结果，用来造出「A 正在执行」的窗口。
type rvFake struct{ cfg map[string]string }

var (
	rvMu        sync.Mutex
	rvLastSpecs map[string]any
	rvBlock     = make(chan error) // ChangePlan 在 rvBlocking 时等这里给结果
	rvBlocking  atomic.Bool
	rvFail      atomic.Bool
	rvCalls     atomic.Int64
)

func (*rvFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: rvFakeName, Type: plugin.TypeProvisioner, Title: "rv", Version: "0"}
}
func (*rvFake) WithConfig(cfg map[string]string) plugin.Plugin { return &rvFake{cfg: cfg} }
func (*rvFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "rv-" + req.InstanceNo, Status: "active"}, nil
}
func (*rvFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*rvFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*rvFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*rvFake) ChangePlan(_ context.Context, _ plugin.ResourceRef, specs map[string]any) error {
	rvCalls.Add(1)
	if rvBlocking.Load() {
		err := <-rvBlock
		rvBlocking.Store(false) // 只拦到这里：排在后面的任务可能马上被后台协程执行，不能也卡住
		if err != nil {
			return err
		}
	} else if rvFail.Load() {
		return errors.New("上游报错（复查）")
	}
	rvMu.Lock()
	rvLastSpecs = specs
	rvMu.Unlock()
	return nil
}
func (*rvFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&rvFake{}) }

func TestReviewChangePlanRunningOldRetriesAfterNewer(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(rvFakeName)
	ep := f.endpoint(rvFakeName, true)
	pid := f.product(rvFakeName, ep)
	si := f.buyActive(pid)

	// A：当场失败落任务（顺带改带宽，看合并时有没有丢）
	rvFail.Store(true)
	a := SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade,
		Specs: map[string]any{"cpu": 2, "bw": 10}})
	rvFail.Store(false)
	if a.TaskID == 0 {
		t.Fatalf("A 应落任务: %+v", a)
	}
	// 发到过上游的变配失败直接待人工（2.6.3.1 A2）。这里模拟管理员核对后手动重试（直接改库、不经 kickTask，
	// 由测试控制执行时机）：A 的重试开始执行，上游很慢（阻塞在 ChangePlan 里）
	if tk := f.task(a.TaskID); tk.Attempts != tk.MaxAttempts {
		t.Fatalf("前置条件：A 当场发到上游失败应直接待人工，得到 %d/%d", tk.Attempts, tk.MaxAttempts)
	}
	f.exec(`UPDATE provision_tasks SET attempts = 0, finished_at = NULL, next_run_at = NOW() WHERE id = $1`, a.TaskID)
	rvBlocking.Store(true)
	done := make(chan struct{})
	go func() { defer close(done); f.runTaskNow(a.TaskID) }()
	deadline := time.Now().Add(5 * time.Second)
	for f.task(a.TaskID).Status != entity.TaskStatusRunning {
		if time.Now().After(deadline) {
			t.Fatal("A 没进入 running")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 这时客户又升配到 4 核：B
	b := SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade,
		Specs: map[string]any{"cpu": 4}})
	if b.TaskID == 0 || b.TaskID == a.TaskID {
		t.Fatalf("B 应排成新任务: %+v", b)
	}
	// A 的这次上游调用失败
	rvBlock <- errors.New("上游超时（复查）")
	<-done

	// B 排队时应把正在执行的 A 的规格并进来（同一项以 B 为准）
	specs, _ := anyToMap(f.task(b.TaskID).Request)["specs"].(map[string]any)
	if anyToInt64(specs["cpu"]) != 4 || anyToInt64(specs["bw"]) != 10 {
		t.Fatalf("B 应带上 A 的规格（cpu 以 B 为准）: %v", specs)
	}

	// 照 cron 的顺序：B 先到期先执行，A 退避到期后再执行。B 排队时系统就另起协程去执行它：来得早，A 还在跑，
	// 被「同一台机器不并发」挡回，由这里执行；来得晚，A 一结束就先抢到了，等它办完
	if claimed := claimTask(ctx, b.TaskID); claimed != nil {
		executeTask(ctx, claimed)
	}
	waitSettled(f, b.TaskID)
	if tb := f.task(b.TaskID); tb.Status != entity.TaskStatusSucceeded {
		t.Fatalf("B 应执行成功: %s %s", tb.Status, tb.LastError)
	}
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, a.TaskID) // 模拟 5 分钟后
	calls := rvCalls.Load()
	if claimed := claimTask(ctx, a.TaskID); claimed != nil {
		executeTask(ctx, claimed)
	}
	rvMu.Lock()
	last := rvLastSpecs
	rvMu.Unlock()
	if anyToInt64(last["cpu"]) != 4 || anyToInt64(last["bw"]) != 10 {
		t.Errorf("最终上游规格应是客户最后买的 cpu=4（带上 A 的 bw=10），得到 %v", last)
	}
	if rvCalls.Load() != calls {
		t.Errorf("旧变配 A 不应再去上游")
	}
	if ta := f.task(a.TaskID); ta.Status != entity.TaskStatusCancelled || !strings.Contains(ta.LastError, "取代") {
		t.Errorf("旧变配 A 应作废（被 B 取代）: %s %q", ta.Status, ta.LastError)
	}
}
