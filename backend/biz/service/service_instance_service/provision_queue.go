package service_instance_service

// 开通时上游账号正忙（plugin.ErrUpstreamBusy）的处理（#124 exec-15）。
//
// 有的上游一个账号只有一个购物车，渠道在自己里面排队；排不到就回 ErrUpstreamBusy，这时还什么都没发到上游：
//   - 任务放回队列，不算失败次数、不告警，过一会儿接着排；
//   - 一直排不到（超过 taskBusyMax，多半是占着的那一方卡死了）就按普通失败算，照常退避、用尽转待人工并告警；
//   - 等的时候撤掉「开始执行了」的记号：这时进程重启，任务照样放回队列，不会被当成「可能已发到上游」转待人工。

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

var (
	// taskBusyRetry 没排到的任务隔多久再来（测试会调短）。
	taskBusyRetry = 5 * time.Second
	// taskBusyMax 从第一次没排到算起，超过这么久就按失败算。
	taskBusyMax = 30 * time.Minute
	// taskBatchQueueWait 每分钟的执行器是一条一条执行的，排队最多等这么久。
	taskBatchQueueWait = 5 * time.Second
)

const taskBusyNote = "排队中：同一个上游账号正在处理别的开通任务，稍后自动继续"

// withTaskQueue 给渠道的排队约定补上「在等 / 排到了」两个回调；MaxWait 沿用外面定的。
func withTaskQueue(ctx context.Context, t *entity.ProvisionTask, safe bool) context.Context {
	q := plugin.UpstreamQueueFrom(ctx)
	q.OnWait = func() {
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE provision_tasks SET result = COALESCE(result, '{}'::jsonb) - 'exec_token', updated_at = NOW()
			WHERE id = $1 AND status = 'running' AND locked_by = $2`, t.Id, t.LockedBy); err != nil {
			hlog.CtxWarnf(ctx, "task %d: 排队时撤掉开始执行的记号: %v", t.Id, err)
		}
	}
	q.OnReady = func() bool { return markExecStarted(ctx, t, safe) }
	return plugin.WithUpstreamQueue(ctx, q)
}

// requeueBusy 把没排到的任务放回队列；返回 false = 排得太久了（或没写进去），按普通失败处理。
// 任务已经不归这次执行的也返回 true：什么都没发到上游，不用再记什么。
func requeueBusy(ctx context.Context, t *entity.ProvisionTask, siID int64) bool {
	since := time.Now()
	if s, _ := anyToMap(t.Result)["upstream_busy_since"].(string); s != "" {
		if at, err := time.Parse(time.RFC3339, s); err == nil {
			since = at
		}
	}
	if time.Since(since) > taskBusyMax {
		return false
	}
	wctx, cancel := writebackCtx(ctx)
	defer cancel()
	tag, err := globals.DB.Pool.Exec(wctx, `
		UPDATE provision_tasks
		   SET status = 'queued', last_error = $2, next_run_at = NOW() + make_interval(secs => $3),
		       result = (COALESCE(result, '{}'::jsonb) - 'exec_token') || jsonb_build_object('upstream_busy_since', $4::text),
		       locked_by = '', updated_at = NOW()
		 WHERE id = $1 AND status = 'running' AND locked_by = $5`,
		t.Id, taskBusyNote, taskBusyRetry.Seconds(), since.Format(time.RFC3339), t.LockedBy)
	if err != nil {
		hlog.CtxWarnf(wctx, "task %d: 排队没排到，放回队列失败: %v", t.Id, err)
		return false
	}
	if tag.RowsAffected() == 1 {
		setHostProvision(wctx, siID, entity.ProvisionStatusQueued, "")
		time.AfterFunc(taskBusyRetry+100*time.Millisecond, func() { kickTask(t.Id) })
	}
	return true
}
