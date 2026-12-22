package service_instance_service

// 管理员暂停时发给上游的原因用固定文案，内部备注只留在本地（2.6.3.1 renew-03）。
//
// 以前转售渠道开了「暂停透传」时，后台暂停弹窗里的「内部备注」被原样当成暂停原因发给上游（上游的管理员、
// 甚至上游给我们开的客户面板都看得到），备注里常写着客户的投诉、风控判断。
// 现在发给上游一律是 upstreamSuspendReason（「代理商暂停」，和渠道没收到原因时的默认值一样），备注照旧只写本地。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestAdminSuspendSendsFixedReasonUpstream(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	t.Cleanup(func() { syncFakeFail.Store(false) })
	pid := f.product(syncFakeName, f.endpoint(syncFakeName, true)) // 接入点转发暂停（相当于开了「暂停透传」）
	note := "内部备注-UPSTREAM-SECRET：客户三次投诉滥发"
	admin := func() *app.RequestContext { return app.NewContext(0) }

	// 1. 后台暂停，上游当场同步成功
	si := f.buyActive(pid)
	syncFakeLastSusp.Store("")
	if _, rc := Get().AdminSuspendServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si.Id, Reason: &note}); rc != code.Success {
		t.Fatalf("后台暂停 %d", rc)
	}
	got, _ := syncFakeLastSusp.Load().(string)
	t.Logf("发给上游的暂停原因：%q", got)
	if got != upstreamSuspendReason || strings.Contains(got, "SECRET") {
		t.Errorf("发给上游的暂停原因应是固定文案 %q，得到 %q", upstreamSuspendReason, got)
	}
	var remark string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(admin_notes, '') FROM service_instances WHERE id = $1`, si.Id).Scan(&remark)
	if remark != note {
		t.Errorf("内部备注照旧写本地，得到 %q", remark)
	}

	// 2. 上游当场失败落重试任务：任务里存的原因（重试时照它发）也不能是内部备注
	si2 := f.buyActive(pid)
	syncFakeFail.Store(true)
	if _, rc := Get().AdminSuspendServiceInstance(ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si2.Id, Reason: &note}); rc != code.Success {
		t.Fatalf("后台暂停 %d", rc)
	}
	syncFakeFail.Store(false)
	tk := f.latestTask(si2.Id, VerbSuspend)
	if tk == nil {
		t.Fatal("上游失败应落重试任务")
	}
	if r := anyToMap(tk.Request)["reason"]; r != upstreamSuspendReason {
		t.Errorf("重试任务里存的暂停原因应是固定文案，得到 %v", r)
	}
	syncFakeLastSusp.Store("")
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, tk.Id)
	f.runTaskNow(tk.Id)
	if got, _ := syncFakeLastSusp.Load().(string); got != upstreamSuspendReason {
		t.Errorf("重试时发给上游的暂停原因应是固定文案，得到 %q", got)
	}
}
