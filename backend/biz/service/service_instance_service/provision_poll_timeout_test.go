package service_instance_service

// 异步开通轮询超时（批次 B 报告第六节第 2 条）。
//
// 以前：轮询超过 30 分钟时 finishTask(failed) 不加次数、next_run_at 仍是 30 秒后，执行器每轮都
// 重新认领、每轮都告警「重试耗尽」，永远停不下来。
// 现在：超时算一次失败，照 1/5/15/60 分钟退避，用尽转待人工、只告警一次；之后每次重试只查进度，
// Provision 只调过一次（不会重复开通）；手动重试重新给 30 分钟窗口，上游开好了照常激活。

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"
)

const pollFakeName = "lcfpollfake"

// pollFake 异步开通的测试渠道：Provision 总是返回 provisioning，进度由 pollFakeDone 控制。
type pollFake struct{}

var (
	pollFakeProvisions atomic.Int64
	pollFakeDone       atomic.Bool
)

func (*pollFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: pollFakeName, Type: plugin.TypeProvisioner, Title: "测试异步渠道", Version: "0"}
}
func (*pollFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	pollFakeProvisions.Add(1)
	return &plugin.ProvisionResult{ExternalID: "poll-" + req.InstanceNo, Status: "provisioning"}, nil
}
func (*pollFake) ProvisionProgress(context.Context, plugin.ResourceRef) (bool, *plugin.InstanceInfo, error) {
	return pollFakeDone.Load(), nil, nil
}
func (*pollFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*pollFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*pollFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*pollFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*pollFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&pollFake{}) }

func TestProvisionPollTimeout(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(pollFakeName)
	pollFakeDone.Store(false)

	si := f.buy(f.product(pollFakeName, 0))
	first := f.waitTask(si.Id)
	id := first.Id
	if first.Status != entity.TaskStatusPolling {
		t.Fatalf("异步开通后任务应进入轮询，得到 %s (%s)", first.Status, first.LastError)
	}
	res := anyToMap(first.Result)
	if res["phase"] != "polling" || res["external_id"] == "" {
		t.Fatalf("进入轮询时应记下 phase / external_id: %v", res)
	}
	provisions := pollFakeProvisions.Load()

	// 1. 30 分钟以内：再查一次仍是轮询，不计失败
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	if tk := f.task(id); tk.Status != entity.TaskStatusPolling || tk.Attempts != 0 {
		t.Fatalf("窗口内应继续轮询且不计失败: status=%s attempts=%d", tk.Status, tk.Attempts)
	}

	// 2. 超时（轮询开始与任务开始都拨到 31 分钟前）：算一次失败，按退避 1 分钟后再来，不告警
	alertsBefore := moneyAlerts(t, alert.ScenarioProvisionFailed)
	f.exec(`UPDATE provision_tasks
	           SET result = result || jsonb_build_object('polling_since', NOW() - INTERVAL '31 minutes'),
	               started_at = NOW() - INTERVAL '31 minutes', next_run_at = NOW()
	         WHERE id = $1`, id)
	f.runTaskNow(id)
	tk := f.task(id)
	if tk.Status != entity.TaskStatusFailed || tk.Attempts != 1 {
		t.Fatalf("超时应按一次失败计: status=%s attempts=%d err=%s", tk.Status, tk.Attempts, tk.LastError)
	}
	if !strings.Contains(tk.LastError, "30 分钟") {
		t.Fatalf("失败原因应写明超时: %q", tk.LastError)
	}
	nextRunIn(t, tk, time.Minute, "超时后第 1 次失败")
	if r := anyToMap(tk.Result); r["phase"] != "polling" || r["external_id"] != res["external_id"] {
		t.Fatalf("超时后 phase / external_id 要原样保留（之后只查进度）: %v", r)
	}
	if got := moneyAlerts(t, alert.ScenarioProvisionFailed); got != alertsBefore {
		t.Fatalf("还没用尽不应告警，告警 %v→%v", alertsBefore, got)
	}
	if h := GetHost(ctx, si.Id); h == nil || h.ProvisionStatus != entity.ProvisionStatusFailed {
		t.Fatalf("超时后主机行开通状态应为 failed: %+v", h)
	}
	if st := instanceStatus(ctx, si.Id); st != repo.ServiceInstanceStatusPending {
		t.Fatalf("实例应停在待开通，status=%d", st)
	}

	// 3. 退避到期再来：只查一次进度，仍没好就再记一次失败（第 2 次之后等 5 分钟）
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	tk = f.task(id)
	if tk.Status != entity.TaskStatusFailed || tk.Attempts != 2 {
		t.Fatalf("第 2 次仍超时应计 2 次: status=%s attempts=%d", tk.Status, tk.Attempts)
	}
	nextRunIn(t, tk, 5*time.Minute, "第 2 次失败")

	// 4. 用尽：转待人工、只告警一次，之后不再被认领
	f.exec(`UPDATE provision_tasks SET attempts = max_attempts - 1, next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	tk = f.task(id)
	if tk.Attempts != tk.MaxAttempts || time.Time(tk.FinishedAt).IsZero() {
		t.Fatalf("用尽后应停在待人工: attempts=%d/%d finished=%v", tk.Attempts, tk.MaxAttempts, tk.FinishedAt)
	}
	if got := moneyAlerts(t, alert.ScenarioProvisionFailed); got != alertsBefore+1 {
		t.Fatalf("用尽时应只告警一次，告警 %v→%v", alertsBefore, got)
	}
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	if again := claimTask(ctx, id); again != nil {
		t.Fatalf("用尽的任务不应再被认领（以前每分钟认领一次、告警一次）")
	}
	// 执行器跑一轮：这条任务不被认领、什么都没变，就不会再告警（告警只在执行时发）。
	// 这里不再比全局告警数：RunProvisionTasks 认领的是全库到期的任务，测试库里别的包留下的任务
	// （比如插件「seed」未启用的开通任务）退避到期时会在这一轮里用尽并告警，和这条任务无关。
	snap := f.task(id)
	RunProvisionTasks(ctx)
	if got := f.task(id); got.Attempts != tk.Attempts || got.Status != entity.TaskStatusFailed ||
		!time.Time(got.UpdatedAt).Equal(time.Time(snap.UpdatedAt)) {
		t.Fatalf("执行器一轮之后用尽的任务不应有变化: %+v", got)
	}

	// 5. 手动重试（实例详情的「重试开通」；任务页的 RetryTaskByID 用同一个重置表达式）：
	//    重新给 30 分钟窗口，第一次查到「没好」继续轮询而不是立刻再超时
	if _, err := RetryProvision(ctx, si, TaskActor{Type: entity.ActorAdmin, ID: 1}); err != nil {
		t.Fatalf("手动重试: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		tk = f.task(id)
		if tk.Status != entity.TaskStatusQueued && tk.Status != entity.TaskStatusRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("手动重试后任务 20 秒内没跑完: %s", tk.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if tk.Status != entity.TaskStatusPolling || tk.Attempts != 0 {
		t.Fatalf("手动重试后应重新轮询（新的 30 分钟窗口）: status=%s attempts=%d err=%s", tk.Status, tk.Attempts, tk.LastError)
	}

	// 6. 上游开好了：再查一次就激活；整个过程 Provision 只调过一次（没有重复开通）
	pollFakeDone.Store(true)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	if tk = f.task(id); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("上游就绪后任务应成功: %s %s", tk.Status, tk.LastError)
	}
	if st := instanceStatus(ctx, si.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("上游就绪后实例应激活，status=%d", st)
	}
	if got := pollFakeProvisions.Load(); got != provisions {
		t.Fatalf("超时、重试都只应查进度，不应重新开通：Provision 调用 %d→%d", provisions, got)
	}
}
