package service_instance_service

// 后台退订、客户退订时发给上游的原因用固定文案，填的原因只留在本地（2.6.3.1 C8，renew-03 的同类）。
//
// 以前后台退订弹窗里管理员填的原因、客户退订时填的原因原样发给上游：转售渠道把它放进上游的退款 / 退订申请
// （智简魔方的 suspend_reason、HTTP 驱动的 reason），上游的管理员看得到。升级前落下的暂停 / 退订重试任务里存的
// 还是原文，执行时同样换成固定文案。需要真实 PostgreSQL。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestTerminateSendsFixedReasonUpstream(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	t.Cleanup(func() { syncFakeFail.Store(false) })
	pid := f.product(syncFakeName, f.endpoint(syncFakeName, true))
	termReason := func(id int64) string {
		var r string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(termination_reason, '') FROM service_instances WHERE id = $1`, id).Scan(&r)
		return r
	}

	// 1. 后台退订，上游当场成功
	note := "内部原因-UPSTREAM-SECRET：风控判定盗刷"
	si := f.buyActive(pid)
	syncFakeLastTerm.Store("")
	if _, rc := Get().AdminTerminateServiceInstance(ctx, app.NewContext(0), &service_instance.AdminActionServiceInstanceReq{Id: si.Id, Reason: &note}); rc != code.Success {
		t.Fatalf("后台退订 %d", rc)
	}
	got, _ := syncFakeLastTerm.Load().(string)
	t.Logf("后台退订发给上游的原因：%q；本地终止原因：%q", got, termReason(si.Id))
	if got != upstreamTerminateReason || strings.Contains(got, "SECRET") {
		t.Errorf("后台退订发给上游的原因应是固定文案 %q，得到 %q", upstreamTerminateReason, got)
	}
	if !strings.Contains(termReason(si.Id), "SECRET") {
		t.Errorf("管理员填的原因照旧写本地，得到 %q", termReason(si.Id))
	}

	// 2. 客户退订，上游当场失败落重试任务：任务里存的、重试时发的都是固定文案
	si2 := f.buyActive(pid)
	cr := "客户原话-CUSTOMER-SECRET：太贵了"
	c := app.NewContext(0)
	c.Set("tenant_id", f.tenant)
	c.Set("tenant_role", "owner")
	syncFakeFail.Store(true)
	if _, rc := Get().DeleteServiceInstance(ctx, c, &service_instance.DeleteServiceInstanceReq{Id: si2.Id, Reason: &cr}); rc != code.Success {
		t.Fatalf("客户退订 %d", rc)
	}
	syncFakeFail.Store(false)
	tk := f.latestTask(si2.Id, VerbTerminate)
	if tk == nil {
		t.Fatal("上游失败应落退订重试任务")
	}
	if r := anyToMap(tk.Request)["reason"]; r != upstreamTerminateReason {
		t.Errorf("重试任务里存的退订原因应是固定文案，得到 %v", r)
	}
	if !strings.Contains(termReason(si2.Id), "CUSTOMER-SECRET") {
		t.Errorf("客户填的原因照旧写本地，得到 %q", termReason(si2.Id))
	}

	// 3. 升级前落下的任务里存的是原文：执行时换成固定文案
	f.exec(`UPDATE provision_tasks SET request = request || jsonb_build_object('reason', $2::text), next_run_at = NOW() WHERE id = $1`, tk.Id, cr)
	syncFakeLastTerm.Store("")
	f.runTaskNow(tk.Id)
	if got, _ := syncFakeLastTerm.Load().(string); got != upstreamTerminateReason {
		t.Errorf("老任务重试时发给上游的退订原因应是固定文案，得到 %q", got)
	}
	if tk = f.task(tk.Id); tk.Status != entity.TaskStatusSucceeded {
		t.Errorf("重试应成功，得到 %s %q", tk.Status, tk.LastError)
	}

	// 4. 暂停同理：升级前落下的后台暂停任务里存的是内部备注
	si3 := f.buyActive(pid)
	syncFakeFail.Store(true)
	if _, rc := Get().AdminSuspendServiceInstance(ctx, app.NewContext(0), &service_instance.AdminActionServiceInstanceReq{Id: si3.Id, Reason: &note}); rc != code.Success {
		t.Fatalf("后台暂停 %d", rc)
	}
	syncFakeFail.Store(false)
	st := f.latestTask(si3.Id, VerbSuspend)
	f.exec(`UPDATE provision_tasks SET request = request || jsonb_build_object('reason', $2::text), next_run_at = NOW() WHERE id = $1`, st.Id, note)
	syncFakeLastSusp.Store("")
	f.runTaskNow(st.Id)
	if got, _ := syncFakeLastSusp.Load().(string); got != upstreamSuspendReason {
		t.Errorf("老的暂停任务重试时发给上游的原因应是固定文案，得到 %q", got)
	}
}
