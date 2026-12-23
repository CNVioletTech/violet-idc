package service_instance_service

// 管理端「开通任务」页的手动重试（交付模块 B4）。
//
// 不改执行路径与重试策略：这里只把一条失败的任务次数清零、立即重排，之后仍由
// executeTask 按原来的退避（1m/5m/15m/1h）和次数上限执行；写法与实例详情里的
// RetryProvision 一致，区别只是按任务 ID 定位，而且任何动词的失败任务都能重排。

import (
	"context"
	"errors"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5"
)

// ErrTaskNotRetryable 任务不是失败状态，或同一实例已有开通任务在排队 / 执行。
var ErrTaskNotRetryable = errors.New("只有失败的任务可以手动重试")

// RetryTaskByID 把一条 failed 任务（重试中或已用尽）清零重排并立即在后台执行一次。
//
// CAS：只改 status='failed' 的行，两个管理员同时点只会成功一次。
// 开通任务另加一道：同一实例已有开通任务在排队 / 执行 / 轮询时不重排，免得开出两台。
func RetryTaskByID(ctx context.Context, taskID int64, actor TaskActor) error {
	if globals.DB == nil || globals.DB.Pool == nil {
		return errors.New("db not ready")
	}
	if actor.Type == "" {
		actor.Type = entity.ActorAdmin
	}
	var (
		siID int64
		verb string
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		UPDATE provision_tasks t
		   SET status = 'queued', attempts = 0, next_run_at = NOW(), last_error = '', finished_at = NULL,
		       result = (`+resetPollingWindowSQL+`) - '`+taskOpsNoticedKey+`',
		       actor_type = $2, actor_id = $3, updated_at = NOW()
		 WHERE t.id = $1 AND t.status = 'failed'
		   AND NOT (t.verb = 'provision' AND EXISTS (
		        SELECT 1 FROM provision_tasks o
		         WHERE o.service_instance_id = t.service_instance_id AND o.verb = 'provision'
		           AND o.id <> t.id AND o.status IN ('queued', 'running', 'polling')))
		 RETURNING t.service_instance_id, t.verb`, taskID, actor.Type, actor.ID).Scan(&siID, &verb)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrTaskNotRetryable
	}
	if err != nil {
		return err
	}
	if verb == entity.TaskVerbProvision {
		setHostProvision(ctx, siID, entity.ProvisionStatusQueued, "")
	}
	kickTask(taskID)
	return nil
}
