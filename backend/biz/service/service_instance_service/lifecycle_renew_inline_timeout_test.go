package service_instance_service

// 当场续费同步卡住时，占位任务被执行器回收再跑一遍，会重复续费（v26-polish B4）。
//
// 当场同步先落一条「执行中」的占位任务，再在调用方自己的 goroutine 里调上游。执行器把「执行中」超过
// taskExecTimeout+2 分钟的任务当成进程死了、放回队列重做。以前当场这一次没有时间上限：上游很慢（或要一期一期续很多期）时，
// 当场还在续，占位已被回收、执行器又跑一遍，两边各读到同一个旧的上游到期日、各自补期数——本地续 1 期，上游被续 2 期。
// 现在当场这次和执行器同一个上限（inlineSyncTimeout = taskExecTimeout），一定在占位被回收之前结束；
// 超时按普通失败落成重试，重试时先读上游到期日再续。
//
// 测试把上限改短到 300 毫秒，把占位的 locked_at 改到 13 分钟前来模拟「过了回收阈值」。

import (
	"context"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres/types"
)

const slowRenewName = "slowrenewuntil"

type slowRenewFake struct{ cfg map[string]string }

var (
	srMu      sync.Mutex
	srDue     = map[string]time.Time{}
	srPaid    int
	srCalls   int
	srEntered = make(chan struct{}, 4)
	srRelease chan struct{}
)

func (*slowRenewFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: slowRenewName, Type: plugin.TypeProvisioner, Title: "slow", Version: "0"}
}
func (*slowRenewFake) WithConfig(cfg map[string]string) plugin.Plugin {
	return &slowRenewFake{cfg: cfg}
}
func (*slowRenewFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "slr-" + req.InstanceNo, Status: "active"}, nil
}
func (*slowRenewFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*slowRenewFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*slowRenewFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*slowRenewFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*slowRenewFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

// RenewUntil 和真插件一样先读上游到期日；第一次调用（当场那次）读完以后上游迟迟不回，直到放行或 ctx 结束。
func (*slowRenewFake) RenewUntil(ctx context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	srMu.Lock()
	srCalls++
	call := srCalls
	due := srDue[ref.ExternalID]
	release := srRelease
	srMu.Unlock()
	if call == 1 {
		srEntered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err() // 真插件的 HTTP 请求随 ctx 结束失败，还没付款
		}
	}
	n, after, err := plugin.RenewPeriods(due, target, plugin.MonthsStep(due, 1))
	if err != nil {
		return nil, err
	}
	srMu.Lock()
	srDue[ref.ExternalID] = srDue[ref.ExternalID].AddDate(0, n, 0)
	srPaid += n
	srMu.Unlock()
	return &plugin.RenewOutcome{UpstreamBefore: due, Periods: n, UpstreamAfter: after}, nil
}

func init() { plugin.Register(&slowRenewFake{}) }

func TestInlineRenewStuckIsNotRunTwice(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(slowRenewName)
	si := f.buyActive(f.product(slowRenewName, f.endpoint(slowRenewName, true)))
	ext := "slr-" + InstanceNoOf(si)

	saved := inlineSyncTimeout
	inlineSyncTimeout = 300 * time.Millisecond
	t.Cleanup(func() { inlineSyncTimeout = saved })

	l0 := time.Now().Add(240 * time.Hour).Truncate(time.Second)
	srMu.Lock()
	srDue[ext], srPaid, srCalls, srRelease = l0, 0, 0, make(chan struct{})
	srMu.Unlock()
	// 管理员续了 1 个月：本地到期 l0 → l0+1 月，上游还是 l0
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, si.Id, l0.AddDate(0, 1, 0))
	s := loadInstanceAnyState(ctx, si.Id)
	s.ExpiresAt = types.ZeroNullJsonTime(l0.AddDate(0, 1, 0))

	done := make(chan SyncOutcome, 1)
	go func() {
		done <- SyncRemote(ctx, s, SyncRequest{Verb: VerbRenew, Trigger: TriggerAdmin, BillingCycle: "monthly", Periods: 1,
			PrevExpires: l0})
	}()
	select {
	case <-srEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("当场续费同步没有调到上游")
	}
	time.Sleep(700 * time.Millisecond) // 超过当场同步的上限（测试里 300 毫秒）

	// 占位「执行中」过了回收阈值：执行器放回队列，再认领执行（以前当场那次这时还在跑）
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - INTERVAL '13 minutes'
	         WHERE service_instance_id = $1 AND verb = 'renew' AND status = 'running'`, si.Id)
	RunProvisionTasks(ctx)
	RunProvisionTasks(ctx)

	srMu.Lock()
	close(srRelease) // 卡住的上游这时才回（修好以后当场那次早已超时退出）
	srMu.Unlock()
	var out SyncOutcome
	select {
	case out = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("当场续费同步没有返回")
	}

	// 当场超时落成的重试任务：到点重试（先读再续）
	if out.TaskID > 0 {
		if tk := f.task(out.TaskID); tk.Status == entity.TaskStatusFailed {
			f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, out.TaskID)
			f.runTaskNow(out.TaskID)
		}
	}

	srMu.Lock()
	defer srMu.Unlock()
	t.Logf("当场结果 %+v；上游调用 %d 次，一共续了 %d 期，上游到期 %s，本地到期 %s",
		out, srCalls, srPaid, srDue[ext].Format("2006-01-02"), l0.AddDate(0, 1, 0).Format("2006-01-02"))
	if srPaid != 1 || !srDue[ext].Equal(l0.AddDate(0, 1, 0)) {
		t.Fatalf("本地续 1 期，上游应只续 1 期、到期对齐本地；实际续了 %d 期、到 %s", srPaid, srDue[ext].Format("2006-01-02"))
	}
	if out.Err == nil || out.TaskID == 0 {
		t.Fatalf("当场同步超时应按失败落成重试任务: %+v", out)
	}
	if tk := f.task(out.TaskID); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("重试应成功: %s %s", tk.Status, tk.LastError)
	}
}

// 当场同步给插件的 ctx 一定带截止时间，且早于执行器回收「执行中」占位的阈值。
func TestInlineSyncDeadlineBeforeStaleReclaim(t *testing.T) {
	if inlineSyncTimeout <= 0 || inlineSyncTimeout >= taskExecTimeout+2*time.Minute {
		t.Fatalf("当场同步上限 %v 必须小于执行器回收阈值 %v", inlineSyncTimeout, taskExecTimeout+2*time.Minute)
	}
}
