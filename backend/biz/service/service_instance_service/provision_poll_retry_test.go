package service_instance_service

// 开通任务页的「重试」（RetryTaskByID）对轮询超时转待人工的任务：和实例详情的「重试开通」一样
// 重新给 30 分钟轮询窗口，只查进度、不重新开通。

import (
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
)

func TestRetryTaskByIDResetsPollingWindow(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(pollFakeName)
	pollFakeDone.Store(false)

	si := f.buy(f.product(pollFakeName, 0))
	id := f.waitTask(si.Id).Id
	provisions := pollFakeProvisions.Load()

	// 造一条「轮询超时、重试用尽」的待人工任务
	f.exec(`UPDATE provision_tasks
	           SET status = 'failed', attempts = max_attempts, finished_at = NOW(), last_error = '渠道开通超过 30 分钟仍未就绪',
	               result = result || jsonb_build_object('polling_since', NOW() - INTERVAL '2 hours'),
	               started_at = NOW() - INTERVAL '2 hours'
	         WHERE id = $1`, id)

	if err := RetryTaskByID(f.ctx, id, TaskActor{Type: entity.ActorAdmin, ID: 1}); err != nil {
		t.Fatalf("任务页重试: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	tk := f.task(id)
	for (tk.Status == entity.TaskStatusQueued || tk.Status == entity.TaskStatusRunning) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		tk = f.task(id)
	}
	if tk.Status != entity.TaskStatusPolling || tk.Attempts != 0 {
		t.Fatalf("任务页重试后应重新轮询（新的 30 分钟窗口）: status=%s attempts=%d err=%s", tk.Status, tk.Attempts, tk.LastError)
	}
	if got := pollFakeProvisions.Load(); got != provisions {
		t.Fatalf("重试只应查进度，不应重新开通：Provision 调用 %d→%d", provisions, got)
	}
}
