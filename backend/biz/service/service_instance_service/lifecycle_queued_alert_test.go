package service_instance_service

// 排队异步做的解除暂停（结清欠费后在付款请求里排队，见复查 S6）第一次失败也马上告警，
// 与当场失败同一口径；当场失败落的任务之后的重试不重复报。

import (
	"testing"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/alert"
)

func TestQueuedUnsuspendAlertsOnFirstFailure(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	ep := f.endpoint(syncFakeName, true)
	si := f.buyActive(f.product(syncFakeName, ep))
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, ep)
	f.exec(`UPDATE service_instances SET status = $2 WHERE id = $1`, si.Id, repo.ServiceInstanceStatusActive)

	before := moneyAlerts(t, alert.ScenarioRemoteSyncFailed)
	id, err := EnqueueRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerOverduePaid})
	if err != nil || id == 0 {
		t.Fatalf("排队: id=%d err=%v", id, err)
	}
	waitSettled(f, id)
	if tk := f.task(id); tk.Attempts != 1 {
		t.Fatalf("排队的解除暂停应执行一次并记第 1 次失败: %+v", tk)
	}
	if got := moneyAlerts(t, alert.ScenarioRemoteSyncFailed) - before; got != 1 {
		t.Fatalf("排队的解除暂停第一次失败应告警 1 次，得到 %v", got)
	}
	// 第二次失败不再报（用尽才报）
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	if got := moneyAlerts(t, alert.ScenarioRemoteSyncFailed) - before; got != 1 {
		t.Fatalf("第二次失败不应再告警，共 %v 次", got)
	}
}
