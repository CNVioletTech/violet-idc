package service_instance_service

// 两个续费同步同时当场做不再多续（复查 N2）。
//
// 续费同步改成「续到本地到期日」以后，两个当场续费同时进来（都没有任务、都不落占位），会各自读到同一个
// 上游到期日、各自按自己的目标补期数，合起来多续（复查人复现：本地共续 2 期，上游被续 3 期）。
// 现在续费同步当场做之前也先落「执行中」占位：后来的那个看到占位改成排队，等占位结束再执行，
// 执行时重读本地到期日和上游到期日，只补剩下的差。
//
// TestReviewConcurrentInlineRenewOverRenews 是复查人的复现测试，断言改成「上游一共只续 2 期」。

import (
	"context"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres/types"
)

const rvRenewName = "rvrenewuntil"

type rvRenewFake struct{ cfg map[string]string }

var (
	rvUpMu    sync.Mutex
	rvUpDue   = map[string]time.Time{}
	rvUpPaid  int
	rvUpDelay = 300 * time.Millisecond
)

func (*rvRenewFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: rvRenewName, Type: plugin.TypeProvisioner, Title: "rv", Version: "0"}
}
func (*rvRenewFake) WithConfig(cfg map[string]string) plugin.Plugin { return &rvRenewFake{cfg: cfg} }
func (*rvRenewFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "rvr-" + req.InstanceNo, Status: "active"}, nil
}
func (*rvRenewFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*rvRenewFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*rvRenewFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*rvRenewFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*rvRenewFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (*rvRenewFake) RenewUntil(_ context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	rvUpMu.Lock()
	due := rvUpDue[ref.ExternalID]
	rvUpMu.Unlock()
	time.Sleep(rvUpDelay) // 读完到期日到下单付款之间的网络耗时
	n, after, err := plugin.RenewPeriods(due, target, plugin.MonthsStep(due, 1))
	if err != nil {
		return nil, err
	}
	rvUpMu.Lock()
	rvUpDue[ref.ExternalID] = rvUpDue[ref.ExternalID].AddDate(0, n, 0)
	rvUpPaid += n
	rvUpMu.Unlock()
	return &plugin.RenewOutcome{UpstreamBefore: due, Periods: n, UpstreamAfter: after}, nil
}

func init() { plugin.Register(&rvRenewFake{}) }

func TestReviewConcurrentInlineRenewOverRenews(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(rvRenewName)
	ep := f.endpoint(rvRenewName, true)
	si := f.buyActive(f.product(rvRenewName, ep))
	ext := "rvr-" + InstanceNoOf(si)

	l0 := time.Now().Add(240 * time.Hour).Truncate(time.Second)
	rvUpMu.Lock()
	rvUpDue[ext] = l0 // 上游与本地原到期对齐
	rvUpPaid = 0
	rvUpMu.Unlock()
	// 管理员连点两次「续 1 个月」：本地先后续成 l0+1 月、l0+2 月，两次同步几乎同时开始
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, si.Id, l0.AddDate(0, 2, 0))
	s1 := loadInstanceAnyState(ctx, si.Id)
	s1.ExpiresAt = types.ZeroNullJsonTime(l0.AddDate(0, 1, 0))
	s2 := loadInstanceAnyState(ctx, si.Id)
	var wg sync.WaitGroup
	outs := make([]SyncOutcome, 2)
	for i, s := range []*entity.ServiceInstance{s1, s2} {
		wg.Add(1)
		go func(i int, s *entity.ServiceInstance) {
			defer wg.Done()
			outs[i] = SyncRemote(ctx, s, SyncRequest{Verb: VerbRenew, Trigger: TriggerAdmin, BillingCycle: "monthly", Periods: 1})
		}(i, s)
		time.Sleep(20 * time.Millisecond)
	}
	wg.Wait()

	// 一个当场做完，另一个排在它后面
	var queued int64
	inline := 0
	for _, o := range outs {
		switch {
		case o.Done && o.TaskID == 0:
			inline++
		case o.Note == "queued" && o.TaskID > 0:
			queued = o.TaskID
		}
	}
	if inline != 1 || queued == 0 {
		t.Fatalf("应一个当场做、一个排队: %+v / %+v", outs[0], outs[1])
	}
	waitSettled(f, queued)
	if tk := f.task(queued); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("排队的续费同步应执行成功: %s %s", tk.Status, tk.LastError)
	}

	var n, placeholders int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE result->>'inline' = 'true' AND status = 'succeeded' AND result ? 'renew')
		FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew'`, si.Id).Scan(&n, &placeholders)
	rvUpMu.Lock()
	defer rvUpMu.Unlock()
	t.Logf("两次同步结果 %+v / %+v；续费任务 %d 条；上游一共续了 %d 期，上游到期 %s，本地到期 %s",
		outs[0], outs[1], n, rvUpPaid, rvUpDue[ext].Format("2006-01-02"), l0.AddDate(0, 2, 0).Format("2006-01-02"))
	if rvUpPaid != 2 || !rvUpDue[ext].Equal(l0.AddDate(0, 2, 0)) {
		t.Errorf("本地共续 2 期，上游应一共续 2 期、到期对齐本地，实际续了 %d 期、到 %s", rvUpPaid, rvUpDue[ext])
	}
	if n != 2 || placeholders != 1 {
		t.Errorf("应有 2 条续费同步任务（当场那条的占位记成功并带续费结果 + 排队那条），得到 %d 条、占位 %d 条", n, placeholders)
	}
}

// 不需要续费同步的渠道（自建虚拟化）：续费同步直接算做完，不落占位任务（否则每次续费任务页都多一条）。
func TestRenewSyncSkipsChannelsWithoutRenew(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(chanFakeName)
	si := f.buyActive(f.product(chanFakeName, f.endpoint(chanFakeName, true)))
	if o := SyncRemote(f.ctx, loadInstanceAnyState(f.ctx, si.Id), SyncRequest{Verb: VerbRenew, Trigger: TriggerRenew, BillingCycle: "monthly", Periods: 1}); !o.Done || o.TaskID != 0 {
		t.Fatalf("自建渠道续费同步应直接做完: %+v", o)
	}
	var n int
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew'`, si.Id).Scan(&n)
	if n != 0 {
		t.Fatalf("自建渠道续费不应留续费同步任务，得到 %d 条", n)
	}
}
