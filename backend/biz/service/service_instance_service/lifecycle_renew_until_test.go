package service_instance_service

// 平台这一侧的「先看上游到期日，不够才续」（复查 M3）：渠道实现了 RenewerUntil 时优先用它，
// 目标是本地实例此刻的到期时间；上游已经够了不续；读不到到期日不盲续（退避重试）；
// 插件说要人处理（字段缺失、期数超上限）直接转待人工、只告警一次。

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

const untilFakeName = "lcfuntilfake"

// untilFake 转售渠道的假实现：上游到期时间存在内存里，按月一期续。
type untilFake struct{ cfg map[string]string }

var (
	untilMu       sync.Mutex
	untilExpiry   = map[string]time.Time{} // 上游到期时间（按上游实例 ID）
	untilTargets  []plugin.RenewTarget     // 每次收到的目标
	untilRenewed  atomic.Int64             // 上游累计续了几期
	untilReadErr  atomic.Bool              // 读到期日失败（网络）
	untilNeedsMan atomic.Bool              // 读到的到期日认不出（要人处理）
)

func (*untilFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: untilFakeName, Type: plugin.TypeProvisioner, Title: "测试续到期渠道", Version: "0"}
}
func (*untilFake) WithConfig(cfg map[string]string) plugin.Plugin { return &untilFake{cfg: cfg} }
func (*untilFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "until-" + req.InstanceNo, Status: "active"}, nil
}
func (*untilFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*untilFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*untilFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*untilFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*untilFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (*untilFake) Renew(context.Context, plugin.ResourceRef, string, int) error {
	return errors.New("平台应优先调 RenewUntil，不该走按期数续")
}
func (*untilFake) RenewUntil(_ context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	untilMu.Lock()
	defer untilMu.Unlock()
	untilTargets = append(untilTargets, target)
	if untilReadErr.Load() {
		return nil, errors.New("读上游主机超时（测试）")
	}
	if untilNeedsMan.Load() {
		return nil, fmt.Errorf("%w：到期日认不出（测试）", plugin.ErrNeedsManual)
	}
	due := untilExpiry[ref.ExternalID]
	if err := plugin.CheckUpstreamDue(due, target.Until); err != nil { // 和真插件一样，先看到期日可不可信
		return nil, err
	}
	n, after, err := plugin.RenewPeriods(due, target, plugin.MonthsStep(due, 1))
	if err != nil {
		return nil, err
	}
	untilExpiry[ref.ExternalID] = after
	untilRenewed.Add(int64(n))
	return &plugin.RenewOutcome{UpstreamBefore: due, Periods: n, UpstreamAfter: after}, nil
}

func init() { plugin.Register(&untilFake{}) }

func TestRenewSyncChecksUpstreamExpiry(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(untilFakeName)
	untilReadErr.Store(false)
	untilNeedsMan.Store(false)
	pid := f.product(untilFakeName, f.endpoint(untilFakeName, true))
	setUpstream := func(si *entity.ServiceInstance, due time.Time) {
		h := GetHost(ctx, si.Id)
		untilMu.Lock()
		untilExpiry[h.ExternalId] = due
		untilMu.Unlock()
	}
	lastTarget := func() plugin.RenewTarget {
		untilMu.Lock()
		defer untilMu.Unlock()
		return untilTargets[len(untilTargets)-1]
	}
	renewTasks := func(siID int64) []entity.ProvisionTask {
		var out []entity.ProvisionTask
		list, _ := ListTasks(ctx, siID, 1, 50)
		for _, tk := range list {
			if tk.Verb == VerbRenew {
				out = append(out, tk)
			}
		}
		return out
	}
	periods := int32(1)

	// 1. 上游已经续过（上游自己开了自动续费）：管理员手工续费，上游不再续；当场做的占位记成功、
	//    结果里写着续了 0 期（复查 N2：续费同步当场做也落占位）
	a := f.buyActive(pid)
	setUpstream(a, time.Time(a.ExpiresAt).AddDate(1, 0, 0))
	before := untilRenewed.Load()
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: a.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	if got, tks := untilRenewed.Load()-before, renewTasks(a.Id); got != 0 || len(tks) != 1 || tks[0].Status != entity.TaskStatusSucceeded {
		t.Fatalf("上游已经够了不应再续、只留一条记成功的占位: 续了 %d 期，任务 %+v", got, tks)
	} else if renew, _ := anyToMap(tks[0].Result)["renew"].(map[string]any); renew == nil || anyToInt64(renew["periods"]) != 0 || renew["upstream_before"] == nil {
		t.Fatalf("占位任务应记下续费结果（续 0 期、上游原到期）: %v", tks[0].Result)
	}
	if tgt := lastTarget(); !tgt.Until.Equal(time.Time(loadInstanceAnyState(ctx, a.Id).ExpiresAt)) || tgt.Periods != 1 ||
		!tgt.LocalFrom.Equal(time.Time(a.ExpiresAt)) {
		t.Fatalf("目标应是本地续费后的到期时间、本次 1 期，LocalFrom 是续费前的到期 %v: %+v", time.Time(a.ExpiresAt), tgt)
	}

	// 2. 客户续费单：上游落后，只续差的那一期，目标就是本地新的到期时间
	b := f.buyActive(pid)
	setUpstream(b, time.Time(b.ExpiresAt))
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("LCFU%d", time.Now().UnixNano())}
	item := &entity.OrderItem{ServiceInstanceId: zeronull.Int8(b.Id), SpecsSnapshot: map[string]any{},
		Quantity: 1, UnitPrice: "1.00", Amount: "1.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	before = untilRenewed.Load()
	if err := provisionRenew(ctx, repo.NewServiceInstanceRepo(), ord, item); err != nil {
		t.Fatal(err)
	}
	if got := untilRenewed.Load() - before; got != 1 {
		t.Fatalf("客户续 1 个月，上游应只续 1 期，得到 %d", got)
	}

	// 3. 读不到上游到期日（网络）：不盲续，落任务退避重试；恢复后重试只续差的，结果记进任务
	c := f.buyActive(pid)
	setUpstream(c, time.Time(c.ExpiresAt))
	untilReadErr.Store(true)
	before = untilRenewed.Load()
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: c.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	tks := renewTasks(c.Id)
	if len(tks) != 1 || tks[0].Status != entity.TaskStatusFailed || tks[0].Attempts != 1 || untilRenewed.Load() != before {
		t.Fatalf("读不到到期日应落任务重试（第 1 次失败）、不盲续: %+v", tks)
	}
	untilReadErr.Store(false)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, tks[0].Id)
	f.runTaskNow(tks[0].Id)
	tk := f.task(tks[0].Id)
	renew, _ := anyToMap(tk.Result)["renew"].(map[string]any)
	if tk.Status != entity.TaskStatusSucceeded || untilRenewed.Load()-before != 1 || anyToInt64(renew["periods"]) != 1 || renew["upstream_before"] == nil {
		t.Fatalf("恢复后重试应只续 1 期，结果记进任务: %s result=%v 续了 %d 期", tk.Status, tk.Result, untilRenewed.Load()-before)
	}
	// 后台任务执行时 LocalFrom 取任务里记下的续费前到期日（复查 N3）
	if tgt := lastTarget(); !tgt.LocalFrom.Equal(time.Time(c.ExpiresAt).Truncate(time.Second)) {
		t.Fatalf("任务执行时 LocalFrom 应是续费前的到期 %v，得到 %v", time.Time(c.ExpiresAt), tgt.LocalFrom)
	}

	// 4. 插件说要人处理（到期日认不出 / 期数超上限）：直接转待人工，只告警一次，不续
	d := f.buyActive(pid)
	setUpstream(d, time.Time(d.ExpiresAt))
	untilNeedsMan.Store(true)
	alerts := moneyAlerts(t, alert.ScenarioProvisionFailed)
	before = untilRenewed.Load()
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: d.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	untilNeedsMan.Store(false)
	tks = renewTasks(d.Id)
	if len(tks) != 1 || tks[0].Attempts != tks[0].MaxAttempts || time.Time(tks[0].FinishedAt).IsZero() || untilRenewed.Load() != before {
		t.Fatalf("要人处理的应直接待人工、不续: %+v", tks)
	}
	if claimTask(ctx, tks[0].Id) != nil {
		t.Fatal("待人工的续费同步不应被执行器认领（不自动重试）")
	}
	if got := moneyAlerts(t, alert.ScenarioProvisionFailed) - alerts; got != 1 {
		t.Fatalf("应只告警一次，得到 %v", got)
	}
}

// 上限按时间算（复查 N3）：本地两年付续 1 期、上游按月，要在上游续 24 期——原来「本地期数 + 12」的上限
// 每次都会把它转人工，现在照常自动续。没记下续费前到期日时，按本地周期 × 期数往回推。
func TestRenewSyncCapByDuration(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(untilFakeName)
	untilReadErr.Store(false)
	untilNeedsMan.Store(false)
	pid := f.product(untilFakeName, f.endpoint(untilFakeName, true))
	setUpstream := func(si *entity.ServiceInstance, due time.Time) {
		h := GetHost(ctx, si.Id)
		untilMu.Lock()
		untilExpiry[h.ExternalId] = due
		untilMu.Unlock()
	}
	renewTasks := func(siID int64) (n int, settled bool) {
		list, _ := ListTasks(ctx, siID, 1, 50)
		settled = true
		for _, tk := range list {
			if tk.Verb == VerbRenew {
				n++
				settled = settled && tk.Status == entity.TaskStatusSucceeded
			}
		}
		return n, settled
	}
	periods := int32(1)

	// 1. 管理员手工续两年付 1 期
	a := f.buyActive(pid)
	f.exec(`UPDATE service_instances SET billing_cycle = 'biennially' WHERE id = $1`, a.Id)
	setUpstream(a, time.Time(a.ExpiresAt))
	before := untilRenewed.Load()
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: a.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	if got := untilRenewed.Load() - before; got != 24 {
		t.Fatalf("本地两年付续 1 期、上游按月，应在上游续 24 期，得到 %d", got)
	}
	if n, ok := renewTasks(a.Id); n != 1 || !ok {
		t.Fatalf("应只有一条记成功的续费同步（不转人工）: %d 条 ok=%v", n, ok)
	}

	// 2. 调用方没记下续费前的到期日：按两年 × 1 期往回推，照样自动续
	b := f.buyActive(pid)
	setUpstream(b, time.Time(b.ExpiresAt))
	f.exec(`UPDATE service_instances SET billing_cycle = 'biennially', expires_at = expires_at + INTERVAL '2 years' WHERE id = $1`, b.Id)
	before = untilRenewed.Load()
	if o := SyncRemote(ctx, loadInstanceAnyState(ctx, b.Id), SyncRequest{Verb: VerbRenew, Trigger: TriggerRenew, BillingCycle: "biennially", Periods: 1}); !o.Done {
		t.Fatalf("没记下续费前到期日时也应自动续: %+v", o)
	}
	if got := untilRenewed.Load() - before; got != 24 {
		t.Fatalf("应在上游续 24 期，得到 %d", got)
	}

	// 3. 上游落后本地续费前的到期 13 个月以上：转待人工，不续
	c := f.buyActive(pid)
	setUpstream(c, time.Time(c.ExpiresAt).AddDate(0, -13, 0))
	before = untilRenewed.Load()
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: c.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	list, _ := ListTasks(ctx, c.Id, 1, 50)
	if untilRenewed.Load() != before || len(list) == 0 || list[0].Verb != VerbRenew || list[0].Attempts != list[0].MaxAttempts {
		t.Fatalf("上游落后 13 个月应转待人工、不续: %+v", list)
	}
}

// 上游到期日远得不合理（复查 N4）：不按「上游已经够了」悄悄记成功，转待人工、只告警一次。
func TestRenewSyncFarFutureUpstreamNeedsManual(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(untilFakeName)
	untilReadErr.Store(false)
	untilNeedsMan.Store(false)
	a := f.buyActive(f.product(untilFakeName, f.endpoint(untilFakeName, true)))
	h := GetHost(ctx, a.Id)
	untilMu.Lock()
	untilExpiry[h.ExternalId] = time.Unix(time.Time(a.ExpiresAt).Unix()*1000, 0) // 毫秒当成秒
	untilMu.Unlock()
	alerts := moneyAlerts(t, alert.ScenarioProvisionFailed)
	before := untilRenewed.Load()
	periods := int32(1)
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: a.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	list, _ := ListTasks(ctx, a.Id, 1, 50)
	if len(list) == 0 || list[0].Verb != VerbRenew || list[0].Status != entity.TaskStatusFailed || list[0].Attempts != list[0].MaxAttempts {
		t.Fatalf("上游到期日远得不合理应转待人工: %+v", list)
	}
	if untilRenewed.Load() != before {
		t.Fatal("不应续")
	}
	if got := moneyAlerts(t, alert.ScenarioProvisionFailed) - alerts; got != 1 {
		t.Fatalf("应告警一次，得到 %v", got)
	}
}
