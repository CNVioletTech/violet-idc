package service_instance_service

// 轮询中的开通任务遇到渠道停用（复查「以后再说」第 3 条）：失败原因以「开通渠道不可用」开头，
// 渠道恢复后能被自动重排；重排后只查进度、不重新开通，上游就绪即激活。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
)

func TestPollingProvisionRequeuedAfterChannelRecovers(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(pollFakeName)
	pollFakeDone.Store(false)

	si := f.buy(f.product(pollFakeName, 0))
	id := f.waitTask(si.Id).Id
	if tk := f.task(id); tk.Status != entity.TaskStatusPolling {
		t.Fatalf("应进入轮询: %s", tk.Status)
	}
	provisions := pollFakeProvisions.Load()

	// 渠道（插件）停用后再查进度：原因要带「开通渠道不可用」前缀
	if err := globals.PluginManager.SetEnabled(ctx, pollFakeName, false); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	tk := f.task(id)
	if tk.Status != entity.TaskStatusFailed || !strings.HasPrefix(tk.LastError, "开通渠道不可用") {
		t.Fatalf("轮询时渠道停用，失败原因应以「开通渠道不可用」开头: %s %q", tk.Status, tk.LastError)
	}
	f.exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = $1`, id) // 转待人工
	if n := RequeueRecoveredChannelTasks(ctx); n != 0 {
		t.Fatalf("渠道还停着不应重排，得到 %d", n)
	}

	// 渠道恢复、上游也开好了：自动重排，只查进度就激活
	if err := globals.PluginManager.SetEnabled(ctx, pollFakeName, true); err != nil {
		t.Fatal(err)
	}
	pollFakeDone.Store(true)
	if n := RequeueRecoveredChannelTasks(ctx); n != 1 {
		t.Fatalf("渠道恢复后轮询中的开通任务应被自动重排，得到 %d", n)
	}
	runUntilSettled(f, id) // 重排只放回队列，由执行器取走执行
	if tk = f.task(id); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("重排后应查到就绪并成功: %s %s", tk.Status, tk.LastError)
	}
	if st := instanceStatus(ctx, si.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("实例应激活，status=%d", st)
	}
	if got := pollFakeProvisions.Load(); got != provisions {
		t.Fatalf("重排后只应查进度，不应重新开通：Provision 调用 %d→%d", provisions, got)
	}
}
