package service_instance_service

// 生命周期同步不再「渠道用不了时悄悄跳过」（批次 B 报告第六节第 1 条）。
//
// 以前：暂停 / 解除暂停 / 退订 / 变配 / 续费同步在渠道用不了时记一条 Warn 就当做完了——本地已暂停 /
// 已终止 / 已升配 / 已续费，上游什么都没动，没有任务、后台看不到。
// 现在：本地照旧先变，上游那一步落成同动词的开通任务（失败第 1 次，1 分钟后重试），失败原因写明
// 「开通渠道不可用：…」，一次都没发到上游。
//
// 本文件只用 main 上就有的入口（后台暂停 / 恢复 / 终止、客户退订、升配单、续费单），
// 把它单独放到 main 原代码上跑会失败，证明测试能抓到这个问题。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

const syncFakeName = "lcfsyncfake"

// syncFake 生命周期测试渠道：支持接入点；五个动作各自计数；syncFakeFail 打开时上游报错。
// 接入点配置 forward=0 时声明「不转发暂停」（模拟没开暂停透传的转售渠道）。
type syncFake struct{ cfg map[string]string }

var (
	syncFakeFail      atomic.Bool
	syncFakeLastRenew atomic.Value // 最近一次续费的「周期×期数」
	syncFakeLastSusp  atomic.Value // 最近一次暂停发给上游的原因
	syncFakeLastTerm  atomic.Value // 最近一次退订发给上游的原因
	syncFakeCalls     = map[string]*atomic.Int64{
		VerbSuspend: {}, VerbUnsuspend: {}, VerbTerminate: {}, VerbChangePlan: {}, VerbRenew: {},
	}
)

func syncFakeTotal() int64 {
	var n int64
	for _, c := range syncFakeCalls {
		n += c.Load()
	}
	return n
}

func (p *syncFake) do(verb string) error {
	syncFakeCalls[verb].Add(1)
	if syncFakeFail.Load() {
		return errors.New("上游报错（测试）")
	}
	return nil
}

func (*syncFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: syncFakeName, Type: plugin.TypeProvisioner, Title: "测试生命周期渠道", Version: "0"}
}
func (*syncFake) WithConfig(cfg map[string]string) plugin.Plugin { return &syncFake{cfg: cfg} }
func (*syncFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "sync-" + req.InstanceNo, Status: "active",
		AccessInfo: map[string]any{plugin.AccessMainIP: "203.0.113.20"}}, nil
}
func (p *syncFake) Suspend(_ context.Context, _ plugin.ResourceRef, reason string) error {
	syncFakeLastSusp.Store(reason)
	return p.do(VerbSuspend)
}
func (p *syncFake) Unsuspend(context.Context, plugin.ResourceRef) error { return p.do(VerbUnsuspend) }
func (p *syncFake) Terminate(_ context.Context, _ plugin.ResourceRef, reason string) error {
	syncFakeLastTerm.Store(reason)
	return p.do(VerbTerminate)
}
func (p *syncFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return p.do(VerbChangePlan)
}
func (p *syncFake) Renew(_ context.Context, _ plugin.ResourceRef, cycle string, periods int) error {
	syncFakeLastRenew.Store(fmt.Sprintf("%s×%d", cycle, periods))
	return p.do(VerbRenew)
}
func (p *syncFake) ForwardsSuspend() bool { return p.cfg["forward"] != "0" }
func (*syncFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&syncFake{}) }

// buyActive 买一台走 syncFake 渠道的机器，等开通任务成功、实例激活。
func (f *chanFixture) buyActive(productID int64) *entity.ServiceInstance {
	f.t.Helper()
	si := f.buy(productID)
	if task := f.waitTask(si.Id); task.Status != entity.TaskStatusSucceeded {
		f.t.Fatalf("开通应成功: %s %s", task.Status, task.LastError)
	}
	deadline := time.Now().Add(5 * time.Second)
	for instanceStatus(f.ctx, si.Id) != repo.ServiceInstanceStatusActive && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if st := instanceStatus(f.ctx, si.Id); st != repo.ServiceInstanceStatusActive {
		f.t.Fatalf("实例应激活，status=%d", st)
	}
	return loadInstanceAnyState(f.ctx, si.Id)
}

// latestTask 实例上某个动作最新的一条任务（没有返回 nil）。
func (f *chanFixture) latestTask(siID int64, verb string) *entity.ProvisionTask {
	f.t.Helper()
	list, _ := ListTasks(f.ctx, siID, 1, 50)
	for i := range list {
		if list[i].Verb == verb {
			return &list[i]
		}
	}
	return nil
}

func TestLifecycleUnavailableChannelNotSkipped(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)

	ep := f.endpoint(syncFakeName, true)
	pid := f.product(syncFakeName, ep)
	insts := make([]*entity.ServiceInstance, 6)
	for i := range insts {
		insts[i] = f.buyActive(pid)
	}
	// 接入点停用：渠道用不了
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, ep)
	sent := syncFakeTotal()

	expect := func(name string, siID int64, verb string, local int16) *entity.ProvisionTask {
		t.Helper()
		if st := instanceStatus(ctx, siID); st != local {
			t.Fatalf("%s：本地状态应照常变成 %d，得到 %d", name, local, st)
		}
		task := f.latestTask(siID, verb)
		if task == nil {
			// 不中断：把每个入口的结果都报出来
			t.Errorf("%s：渠道用不了时应落一条「%s」任务重试，而不是悄悄跳过", name, verb)
			return nil
		}
		if task.Status != entity.TaskStatusFailed || task.Attempts != 1 {
			t.Fatalf("%s：任务应记第 1 次失败: status=%s attempts=%d", name, task.Status, task.Attempts)
		}
		if !strings.HasPrefix(task.LastError, "开通渠道不可用") || !strings.Contains(task.LastError, "已停用") {
			t.Fatalf("%s：失败原因应写明渠道不可用、接入点已停用: %q", name, task.LastError)
		}
		nextRunIn(t, task, time.Minute, name)
		return task
	}
	admin := func() *app.RequestContext { return app.NewContext(0) }

	// 1. 后台暂停
	if _, rc := Get().AdminSuspendServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: insts[0].Id}); rc != code.Success {
		t.Fatalf("后台暂停: %d", rc)
	}
	expect("后台暂停", insts[0].Id, VerbSuspend, repo.ServiceInstanceStatusSuspended)

	// 2. 后台恢复（实例先直接置成已暂停，不留暂停任务）
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() WHERE id = $1`, insts[1].Id)
	if _, rc := Get().AdminUnsuspendServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: insts[1].Id}); rc != code.Success {
		t.Fatalf("后台恢复: %d", rc)
	}
	expect("后台恢复", insts[1].Id, VerbUnsuspend, repo.ServiceInstanceStatusActive)

	// 3. 后台终止：主机行标「终止失败」
	if _, rc := Get().AdminTerminateServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: insts[2].Id}); rc != code.Success {
		t.Fatalf("后台终止: %d", rc)
	}
	expect("后台终止", insts[2].Id, VerbTerminate, repo.ServiceInstanceStatusTerminated)
	if h := GetHost(ctx, insts[2].Id); h == nil || h.ProvisionStatus != entity.ProvisionStatusTerminateFailed {
		t.Errorf("后台终止：主机行应标 terminate_failed（以前当成功复位成 none）: %+v", h)
	}

	// 4. 客户退订
	cust := app.NewContext(0)
	cust.Set("tenant_id", f.tenant)
	if _, rc := Get().DeleteServiceInstance(ctx, cust, &service_instance.DeleteServiceInstanceReq{Id: insts[3].Id}); rc != code.Success {
		t.Fatalf("客户退订: %d", rc)
	}
	expect("客户退订", insts[3].Id, VerbTerminate, repo.ServiceInstanceStatusTerminated)

	// 5. 客户升配单付款
	siRepo := repo.NewServiceInstanceRepo()
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("LCF%d", time.Now().UnixNano())}
	up := &entity.OrderItem{ServiceInstanceId: zeronull.Int8(insts[4].Id), SpecsSnapshot: map[string]any{"cpu": 4},
		Quantity: 1, UnitPrice: "2.00", Amount: "1.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	if err := provisionUpgrade(ctx, siRepo, ord, up); err != nil {
		t.Fatalf("升配: %v", err)
	}
	expect("客户升配", insts[4].Id, VerbChangePlan, repo.ServiceInstanceStatusActive)

	// 6. 客户续费单付款（渠道实现了续费同步）
	rn := &entity.OrderItem{ServiceInstanceId: zeronull.Int8(insts[5].Id), SpecsSnapshot: map[string]any{},
		Quantity: 1, UnitPrice: "1.00", Amount: "1.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	if err := provisionRenew(ctx, siRepo, ord, rn); err != nil {
		t.Fatalf("续费: %v", err)
	}
	expect("客户续费", insts[5].Id, VerbRenew, repo.ServiceInstanceStatusActive)

	if got := syncFakeTotal(); got != sent {
		t.Fatalf("渠道用不了时一次都不应发到上游，插件调用 %d→%d", sent, got)
	}
}
