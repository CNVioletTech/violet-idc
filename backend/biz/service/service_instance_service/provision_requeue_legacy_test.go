package service_instance_service

// 渠道恢复后自动重排，对「发没发过上游不知道」的不幂等任务一律不排（2.6.3.1 B1、C7；复核复现改写成正式测试）。
//
//   B1 升级前就失败过的开通 / 变配任务：那时还不记 upstream_called，没有标记不等于没发过。以前照样重排、再下一单。
//      现在只有从第 1 次执行起就由新版本经手（result.upstream_tracked）的才按标记判断，老任务留在待人工。
//   C7 轮询阶段却没有机器号的开通：执行器查不了进度，以前会重新下单，重排却把它当成「轮询中、幂等」照排。
//      现在执行器直接转待人工，重排也不排。
// 需要真实 PostgreSQL。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
)

// 升级前失败的开通任务（result 里没有任何标记），最后一次是「开通渠道不可用」：渠道恢复后不能自动重排。
func TestRequeueSkipsLegacyProvisionWithoutMarker(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(idemFakeName)
	idemFakeFail.Store(true)
	t.Cleanup(func() { idemFakeFail.Store(false) })
	si := f.buy(f.product(idemFakeName, 0))
	id := f.waitTask(si.Id).Id
	// 模拟升级前的老任务：第 1 次发到上游失败时没记 upstream_called；之后渠道停用，最后一次是「开通渠道不可用」，转待人工
	f.exec(`UPDATE provision_tasks SET status = 'failed', attempts = max_attempts, finished_at = NOW(),
	        last_error = '开通渠道不可用：开通插件「lcfidemfake」未启用', result = '{}'::jsonb WHERE id = $1`, id)
	idemFakeFail.Store(false)
	before := idemFakeProvisions.Load()
	n := RequeueRecoveredChannelTasks(ctx)
	RunProvisionTasks(ctx)
	tk := f.task(id)
	t.Logf("老任务：自动重排 %d 条，任务 %s result=%v，上游开通又调了 %d 次", n, tk.Status, tk.Result, idemFakeProvisions.Load()-before)
	if idemFakeProvisions.Load()-before != 0 || anyToMap(tk.Result)["auto_requeued_at"] != nil {
		t.Errorf("升级前就失败过的开通（没有标记）不应自动重排、再下一单")
	}
}

// 变配同理：新版本经手、确实没发出去过的照排；升级前的老任务（没有标记）不排。
func TestRequeueChangePlanNeedsTrackedMarker(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	ep := f.endpoint(syncFakeName, true)
	pid := f.product(syncFakeName, ep)
	fresh, legacy := f.buyActive(pid), f.buyActive(pid)
	f.exec(`UPDATE provisioner_endpoints SET enabled = false, updated_at = NOW() WHERE id = $1`, ep)
	plan := func(si *entity.ServiceInstance) int64 {
		t.Helper()
		o := SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: map[string]any{"cpu": 4}})
		if o.TaskID == 0 {
			t.Fatalf("变配应落任务: %+v", o)
		}
		return o.TaskID
	}
	tFresh, tLegacy := plan(fresh), plan(legacy)
	f.exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = ANY($1)`, []int64{tFresh, tLegacy})
	if tk := f.task(tFresh); !strings.HasPrefix(tk.LastError, "开通渠道不可用") || anyToMap(tk.Result)["upstream_tracked"] != true {
		t.Fatalf("前置条件：新版本落的失败任务应记 upstream_tracked、最后一次是渠道不可用，得到 %q %v", tk.LastError, tk.Result)
	}
	f.exec(`UPDATE provision_tasks SET result = '{}'::jsonb WHERE id = $1`, tLegacy) // 升级前落的：没有任何标记

	f.exec(`UPDATE provisioner_endpoints SET enabled = true, updated_at = NOW() WHERE id = $1`, ep)
	RequeueRecoveredChannelTasks(ctx)
	if tk := f.task(tFresh); anyToMap(tk.Result)["auto_requeued_at"] == nil {
		t.Errorf("新版本经手、一次都没发到上游的变配应自动重排，得到 %s %v", tk.Status, tk.Result)
	}
	if tk := f.task(tLegacy); anyToMap(tk.Result)["auto_requeued_at"] != nil || tk.Status != entity.TaskStatusFailed {
		t.Errorf("升级前的变配（没有标记）不应自动重排，得到 %s %v", tk.Status, tk.Result)
	}
}

// C7：轮询阶段却没有机器号的开通——执行器不能重新下单，转待人工；渠道恢复后也不自动重排。
func TestPollingWithoutExternalIDNotReordered(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(idemFakeName)
	idemFakeFail.Store(true)
	t.Cleanup(func() { idemFakeFail.Store(false) })
	si := f.buy(f.product(idemFakeName, 0))
	id := f.waitTask(si.Id).Id
	idemFakeFail.Store(false)
	before := idemFakeProvisions.Load()

	// 执行器：上一次上游回了「开通中」却没有机器号
	f.exec(`UPDATE provision_tasks SET status = 'failed', attempts = 1, finished_at = NULL, next_run_at = NOW(),
	        last_error = '', result = '{"phase": "polling", "upstream_tracked": true}'::jsonb WHERE id = $1`, id)
	f.runTaskNow(id)
	tk := f.task(id)
	t.Logf("执行器：%s %d/%d %q", tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError)
	if n := idemFakeProvisions.Load() - before; n != 0 || tk.Status != entity.TaskStatusFailed || tk.Attempts != tk.MaxAttempts {
		t.Fatalf("轮询中却没有机器号的开通不应重新下单、应转待人工：上游开通 %d 次，任务 %s %d/%d", n, tk.Status, tk.Attempts, tk.MaxAttempts)
	}

	// 自动重排：同样的任务、最后一次是渠道不可用，也不排
	f.exec(`UPDATE provision_tasks SET last_error = '开通渠道不可用：开通插件「lcfidemfake」未启用', finished_at = NOW(),
	        result = '{"phase": "polling", "upstream_tracked": true, "upstream_called": true}'::jsonb WHERE id = $1`, id)
	RequeueRecoveredChannelTasks(ctx)
	RunProvisionTasks(ctx)
	if tk = f.task(id); anyToMap(tk.Result)["auto_requeued_at"] != nil || idemFakeProvisions.Load()-before != 0 {
		t.Fatalf("轮询中却没有机器号、发到过上游的开通不应自动重排，得到 %s %v", tk.Status, tk.Result)
	}
}
