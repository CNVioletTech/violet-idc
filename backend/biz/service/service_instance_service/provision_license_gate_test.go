package service_instance_service

// 第三方「开通类」收费插件授权失效后只挡新开通（主人 12-14 定 Q71，照支付插件「只挡新发起、回调退款照常」）。
//
// 走真实入口：授权有效时买一台开好；授权变成不可用（被吊销 / 断网太久）以后——
//   - 已开出来的机器：开关机、查状态、后台暂停 / 恢复、续费同步、后台终止（到期处理）照常发到渠道；
//   - 新买的：开通任务失败（原因写「暂停新开通」），一次都没调渠道的 Provision，实例不激活；
//     转了待人工以后，授权没恢复不自动重排；授权恢复后自动重排，重排后开得出来。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

const paidProvFakeName = "lcfpaidprovfake"

// paidProvFake 清单标了收费的开通插件（模拟第三方 WASM / 外部插件）：每个动作各自计数。
type paidProvFake struct{ cfg map[string]string }

var paidProvCalls = map[string]*atomic.Int64{
	"provision": {}, "power": {}, "status": {},
	VerbSuspend: {}, VerbUnsuspend: {}, VerbTerminate: {}, VerbChangePlan: {}, VerbRenew: {},
}

func (*paidProvFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: paidProvFakeName, Type: plugin.TypeProvisioner, Title: "测试收费开通渠道",
		Version: "0", RequiresLicense: true}
}
func (*paidProvFake) WithConfig(cfg map[string]string) plugin.Plugin { return &paidProvFake{cfg: cfg} }
func (*paidProvFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	paidProvCalls["provision"].Add(1)
	return &plugin.ProvisionResult{ExternalID: "paid-" + req.InstanceNo, Status: "active",
		AccessInfo: map[string]any{plugin.AccessMainIP: "203.0.113.71"}}, nil
}
func (*paidProvFake) Suspend(context.Context, plugin.ResourceRef, string) error {
	paidProvCalls[VerbSuspend].Add(1)
	return nil
}
func (*paidProvFake) Unsuspend(context.Context, plugin.ResourceRef) error {
	paidProvCalls[VerbUnsuspend].Add(1)
	return nil
}
func (*paidProvFake) Terminate(context.Context, plugin.ResourceRef, string) error {
	paidProvCalls[VerbTerminate].Add(1)
	return nil
}
func (*paidProvFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	paidProvCalls[VerbChangePlan].Add(1)
	return nil
}
func (*paidProvFake) Renew(context.Context, plugin.ResourceRef, string, int) error {
	paidProvCalls[VerbRenew].Add(1)
	return nil
}
func (*paidProvFake) Power(context.Context, plugin.ResourceRef, string) error {
	paidProvCalls["power"].Add(1)
	return nil
}
func (*paidProvFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	paidProvCalls["status"].Add(1)
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&paidProvFake{}) }

func TestPaidProvisionerLicenseLostOnlyBlocksNew(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(paidProvFakeName)
	t.Cleanup(func() { license.SetStatusForTest(nil) })
	licensed := func() {
		license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{paidProvFakeName}})
	}
	lost := func() {
		license.SetStatusForTest(&license.Status{State: license.StateUnavailable, Features: []string{paidProvFakeName}})
	}

	ep := f.endpoint(paidProvFakeName, true)
	pid := f.product(paidProvFakeName, ep)

	// 授权有效时开出来几台
	licensed()
	insts := make([]*entity.ServiceInstance, 4)
	for i := range insts {
		insts[i] = f.buyActive(pid)
	}

	// 授权不可用
	lost()
	calls := func(k string) int64 { return paidProvCalls[k].Load() }
	sentTo := func(what, k string, before int64) {
		t.Helper()
		if got := calls(k); got != before+1 {
			t.Fatalf("%s：授权不可用时已开通的实例应照常发到渠道（%s 调用 %d→%d）", what, k, before, got)
		}
	}
	noChannelFailure := func(what string, siID int64, verb string) {
		t.Helper()
		if task := f.latestTask(siID, verb); task != nil && strings.Contains(task.LastError, "开通渠道不可用") {
			t.Fatalf("%s：不该因为授权落成「渠道不可用」的失败任务: %q", what, task.LastError)
		}
	}
	admin := func() *app.RequestContext { return app.NewContext(0) }

	// 1. 开关机、查状态
	before := calls("power")
	if rc := PowerInstance(ctx, insts[0], "reboot"); rc != code.Success {
		t.Fatalf("开关机：授权不可用时应照常，得到 %d", rc)
	}
	sentTo("开关机", "power", before)
	before = calls("status")
	if _, rc := RemoteStatusOf(ctx, insts[0]); rc != code.Success {
		t.Fatalf("查状态：授权不可用时应照常，得到 %d", rc)
	}
	sentTo("查状态", "status", before)
	// 面板类操作（重装、救援、快照…）都经 boundPlugin 取渠道
	if _, _, rc := boundPlugin(ctx, insts[0]); rc != code.Success {
		t.Fatalf("重装 / 救援等面板操作取渠道：授权不可用时应照常，得到 %d", rc)
	}

	// 2. 到期处理：后台暂停、恢复
	before = calls(VerbSuspend)
	if _, rc := Get().AdminSuspendServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: insts[1].Id}); rc != code.Success {
		t.Fatalf("后台暂停: %d", rc)
	}
	sentTo("后台暂停", VerbSuspend, before)
	noChannelFailure("后台暂停", insts[1].Id, VerbSuspend)
	before = calls(VerbUnsuspend)
	if _, rc := Get().AdminUnsuspendServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: insts[1].Id}); rc != code.Success {
		t.Fatalf("后台恢复: %d", rc)
	}
	sentTo("后台恢复", VerbUnsuspend, before)
	noChannelFailure("后台恢复", insts[1].Id, VerbUnsuspend)

	// 3. 续费同步
	siRepo := repo.NewServiceInstanceRepo()
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("Q71%d", time.Now().UnixNano())}
	rn := &entity.OrderItem{ServiceInstanceId: zeronull.Int8(insts[2].Id), SpecsSnapshot: map[string]any{},
		Quantity: 1, UnitPrice: "1.00", Amount: "1.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	before = calls(VerbRenew)
	if err := provisionRenew(ctx, siRepo, ord, rn); err != nil {
		t.Fatalf("续费: %v", err)
	}
	sentTo("续费同步", VerbRenew, before)
	noChannelFailure("续费同步", insts[2].Id, VerbRenew)

	// 4. 到期处理：后台终止
	before = calls(VerbTerminate)
	if _, rc := Get().AdminTerminateServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: insts[3].Id}); rc != code.Success {
		t.Fatalf("后台终止: %d", rc)
	}
	sentTo("后台终止", VerbTerminate, before)
	noChannelFailure("后台终止", insts[3].Id, VerbTerminate)

	// 5. 新开通：挡住
	before = calls("provision")
	si := f.buy(pid)
	task := f.waitTask(si.Id)
	if task.Status != entity.TaskStatusFailed || !strings.HasPrefix(task.LastError, "开通渠道不可用") ||
		!strings.Contains(task.LastError, "暂停新开通") {
		t.Fatalf("新开通：授权不可用时任务应失败、原因写「暂停新开通」: status=%s err=%q", task.Status, task.LastError)
	}
	if calls("provision") != before {
		t.Fatal("新开通：授权不可用时一次都不应调渠道的 Provision")
	}
	if st := instanceStatus(ctx, si.Id); st != repo.ServiceInstanceStatusPending {
		t.Fatalf("新开通：实例不应激活，status=%d", st)
	}

	// 6. 转了待人工：授权没恢复不自动重排；恢复后自动重排、开得出来
	f.exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = $1`, task.Id)
	RequeueRecoveredChannelTasks(ctx)
	if got := f.task(task.Id); got.Status != entity.TaskStatusFailed {
		t.Fatalf("授权没恢复时不该自动重排新开通任务: %s", got.Status)
	}
	licensed()
	RequeueRecoveredChannelTasks(ctx)
	if got := f.task(task.Id); got.Status != entity.TaskStatusQueued {
		t.Fatalf("授权恢复后应自动重排: status=%s err=%q", got.Status, got.LastError)
	}
	f.runTaskNow(task.Id)
	if calls("provision") != before+1 {
		t.Fatal("重排后应真的调渠道开通")
	}
	deadline := time.Now().Add(5 * time.Second)
	for instanceStatus(ctx, si.Id) != repo.ServiceInstanceStatusActive && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if st := instanceStatus(ctx, si.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("授权恢复、重排后实例应激活，status=%d", st)
	}
}
