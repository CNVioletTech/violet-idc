package service_instance_service

// 开通/生命周期任务（provision_tasks）与任务运行器。
//
// 之前的开通是 provisionNew 里的一次同步函数调用：失败只打日志，实例照样
// status=1「运行中」，orders.extra.provisioned_at 已置位所以对账也捞不到 ——
// 远端没开出来、本地显示正常、没有任何自动或手动重试入口。
//
// 现在：
//   - provisionNew 建实例（status=0 待开通）并落一条 provision 任务；
//   - 任务运行器（cron 每分钟 + 入队后立即 kick）认领并执行，失败按退避重试，
//     耗尽后停在 failed + 告警，管理端可「重试开通」或「手工激活」；
//   - 渠道返回 provisioning 且实现了 ProvisionPoller 的，任务进入 polling 直到就绪；
//     上游收了款、连机器号都还没有的（plugin.ErrProvisionPending）同样进 polling，按凭据查；
//   - 开通成功才把实例翻成 status=1 并发 service.activated。
//
// 订单认领（provisioned_at）职责不变：它只保证「一单只建一次实例」，
// 远端开通的幂等由插件自己的按 InstanceNo 查重保证。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	taskDefaultMaxAttempts = 5
	taskPollInterval       = 30 * time.Second
	taskPollTimeout        = 30 * time.Minute
	taskClaimBatch         = 20
)

// taskExecTimeout 一条任务调上游的时间上限（executeTask）。变量只为测试能改短。
var taskExecTimeout = 10 * time.Minute

// taskWritebackTimeout 调完上游以后写库（写主机行、激活实例、记任务结果）的时间上限（E7）。
// 执行上限 10 分钟 + 这 30 秒，仍在执行器回收「执行中」的阈值（执行上限 + 2 分钟）之内。
var taskWritebackTimeout = 30 * time.Second

// writebackCtx 调完上游以后写库用的 ctx（E7）：和执行上限脱钩，另给 taskWritebackTimeout。
// 以前写库也用调上游的那个 ctx：上游正好在执行上限边上回来，写主机行、激活实例、记任务结果全都因为 ctx 已过期
// 写不进去，任务停在「执行中」，12 分钟后被当成进程死了放回队列再做一遍——通用上游的开通是「下单 + 付款」，
// 再做一遍就在上游多开一台；上游一直慢的话每 12 分钟重来一次，失败次数不加、也不告警。
func writebackCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), taskWritebackTimeout)
}

// taskBackoff 第 n 次失败后的等待。
func taskBackoff(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return time.Minute
	case attempt == 2:
		return 5 * time.Minute
	case attempt == 3:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

var taskWorkerID = func() string {
	h, _ := os.Hostname()
	return h + "#" + strconv.Itoa(os.Getpid())
}()

// newClaimToken 一次认领独有的令牌（写进 locked_by）：进程标识 + 随机串。
// 只用进程标识不够：同一进程里各轮执行器、各次立即执行都是同一个值，认不出「这条任务还归不归这一次认领」。
func newClaimToken() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	id := taskWorkerID
	if len(id) > 100 { // locked_by 是 varchar(128)
		id = id[:100]
	}
	return id + "#" + hex.EncodeToString(b[:])
}

// TaskActor 任务/日志的操作人。
type TaskActor struct {
	Type string
	ID   int64
}

var systemActor = TaskActor{Type: entity.ActorSystem}

// EnqueueTask 落一条任务并立即在后台尝试执行一次（不等 cron）。
func EnqueueTask(ctx context.Context, si *entity.ServiceInstance, verb string, orderID int64, actor TaskActor, request map[string]any, maxAttempts int) (int64, error) {
	if si == nil || globals.DB == nil || globals.DB.Pool == nil {
		return 0, errors.New("db not ready")
	}
	if maxAttempts <= 0 {
		maxAttempts = taskDefaultMaxAttempts
	}
	if actor.Type == "" {
		actor.Type = entity.ActorSystem
	}
	reqRaw, _ := sonic.Marshal(protectAccessInfo(ctx, request))
	if len(reqRaw) == 0 {
		reqRaw = []byte("{}")
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		                             next_run_at, request, actor_type, actor_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'queued', 0, $5, NOW(), $6::jsonb, $7, $8, NOW(), NOW())
		RETURNING id`,
		si.Id, orderID, si.TenantId, verb, maxAttempts, string(reqRaw), actor.Type, actor.ID).Scan(&id)
	if err != nil {
		return 0, err
	}
	if verb == entity.TaskVerbProvision {
		setHostProvision(ctx, si.Id, entity.ProvisionStatusQueued, "")
	}
	kickTask(id)
	return id, nil
}

// kickTask 后台立即认领并执行指定任务（入队后不必等下一轮 cron）。
func kickTask(id int64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), taskExecTimeout+time.Minute)
		defer cancel()
		if t := claimTask(ctx, id); t != nil {
			executeTask(ctx, t)
		}
	}()
}

// noOtherRunningSQL 认领条件：同一台机器上没有别的任务正在执行（生命周期同步规则 4，见 lifecycle_sync.go）。
// 防止两条上游动作同时落在一台机器上（例如旧的暂停还在跑，新的解除暂停就开始了）。
// 上游正在改归属（过户，任务在轮询中）也算正在执行：上游在关机、换网络、再开机，别的动作排在后面。
// 进程中途死掉留下的 running 会被 RunProvisionTasks 在执行上限过后放回队列，不会一直挡着。
const noOtherRunningSQL = `NOT EXISTS (SELECT 1 FROM provision_tasks o
	                WHERE o.service_instance_id = provision_tasks.service_instance_id
	                  AND (o.status = 'running' OR ` + transferringSQL + `) AND o.id <> provision_tasks.id)`

// taskClaimLockSQL 所有认领（立即执行的 kickTask、每分钟的执行器、各副本）排队用的事务级咨询锁（upgrade-01）。
// 规则 4 靠认领语句里的 noOtherRunningSQL，但两条认领语句同时执行时，NOT EXISTS 看到的都是对方提交之前的数据，
// 同一台机器的两条任务会被同时认领、并发执行（两条续费同步各按同一个上游到期日补差额，上游被多续）。
// 认领语句在拿到这把锁之后才开始（READ COMMITTED 下每条语句重新取快照），一定看得见前一个认领已提交的 running。
// 认领只是一条 UPDATE，排队的代价很小；执行不在锁里。
const taskClaimLockSQL = `SELECT pg_advisory_xact_lock(hashtextextended('provision_task_claim', 0))`

var (
	// taskClaimLockTimeout 认领事务等锁的上限（测试会调短）。
	taskClaimLockTimeout = 5 * time.Second
	// taskClaimIdleTimeout 认领事务空闲的上限：拿着认领锁的事务卡住时由服务端断开（测试会调短）。
	taskClaimIdleTimeout = 30 * time.Second
)

// lockTaskClaims 认领事务的开头：先给这个事务设两个超时，再排队拿认领锁。
//
// 认领锁是全站一把（所有副本、每分钟的执行器、每次立即执行都排在它后面），不设超时的话，持锁的事务一旦卡住
// （连接静默断开：跨机网络抖断、虚拟机暂停，服务端收不到 FIN，要等 TCP 保活约 2 小时才释放），全站认领停摆，
// 每分钟的执行器各占一个连接排队，约 20 分钟占满连接池，整个进程都卡住（2.6.0.2 exec 路复核）。
//   - lock_timeout：等锁（以及认领语句等行锁）最多 taskClaimLockTimeout，拿不到这一轮就放弃、把连接还回去；
//     正常的认领只是一条 UPDATE，排队是毫秒级，碰不到这个上限；立即执行放弃了也有每分钟的执行器兜底。
//   - idle_in_transaction_session_timeout：这个事务拿着锁空闲超过 taskClaimIdleTimeout，服务端直接断开会话、释放锁，
//     不用等 TCP 保活。
//
// 不用 pg_try_advisory_xact_lock「拿不到就跳过」：各副本的执行器都在每分钟第 0 秒触发，正常情况下也常撞在一起，
// 一撞就整轮跳过、立即执行也落空，任务要多等一分钟；等几秒的上限既不丢轮次，也不会一直挂着。
// 两个设置都是 set_config(..., true)，只在这个事务里生效。
func lockTaskClaims(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true), set_config('idle_in_transaction_session_timeout', $2, true)`,
		strconv.FormatInt(taskClaimLockTimeout.Milliseconds(), 10)+"ms", strconv.FormatInt(taskClaimIdleTimeout.Milliseconds(), 10)+"ms"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, taskClaimLockSQL); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "55P03" { // lock_not_available
			return fmt.Errorf("认领锁 %v 内没拿到（有别的认领事务卡住了），这一轮先不认领: %w", taskClaimLockTimeout, err)
		}
		return err
	}
	return nil
}

// claimTx 在认领锁下执行一条认领语句（UPDATE … RETURNING *），提交以后返回认领到的任务。
func claimTx(ctx context.Context, sql string, args ...any) ([]entity.ProvisionTask, error) {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockTaskClaims(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	tasks, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.ProvisionTask])
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return tasks, nil
}

// claimTask 认领一条到期任务（按 id）；抢不到返回 nil。
func claimTask(ctx context.Context, id int64) *entity.ProvisionTask {
	tasks, err := claimTx(ctx, `
		UPDATE provision_tasks
		   SET status = 'running', locked_by = $2, locked_at = NOW(),
		       result = COALESCE(result, '{}'::jsonb) || jsonb_build_object('claim_token', md5($2::varchar)),
		       started_at = COALESCE(started_at, NOW()), updated_at = NOW()
		 WHERE id = $1
		   AND status IN ('queued', 'failed', 'polling')
		   AND (next_run_at IS NULL OR next_run_at <= NOW())
		   AND attempts < max_attempts
		   AND `+noOtherRunningSQL+`
		 RETURNING *`, id, newClaimToken())
	if err != nil {
		hlog.CtxWarnf(ctx, "task: claim %d: %v", id, err)
		return nil
	}
	if len(tasks) == 0 {
		return nil
	}
	return &tasks[0]
}

// RunProvisionTasks 认领一批到期任务并执行（cron 每分钟调用）。
// 返回处理条数。多副本安全：认领在认领锁下排队（同一台机器不会被两个认领同时拿走，upgrade-01）+ SKIP LOCKED + 状态 CAS；认领写本次独有的令牌，每条执行前按令牌续租，
// 排在批尾、轮到时已被回收（又被别的一轮接手）的不再执行（renew-01）。
func RunProvisionTasks(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	tasks, err := claimTx(ctx, `
		WITH due AS (
		    SELECT id FROM provision_tasks
		     WHERE status IN ('queued', 'failed', 'polling')
		       AND (next_run_at IS NULL OR next_run_at <= NOW())
		       AND attempts < max_attempts
		       AND `+noOtherRunningSQL+`
		     ORDER BY next_run_at NULLS FIRST, id
		     LIMIT `+strconv.Itoa(taskClaimBatch)+`
		     FOR UPDATE SKIP LOCKED)
		UPDATE provision_tasks t
		   SET status = 'running', locked_by = $1, locked_at = NOW(),
		       result = COALESCE(t.result, '{}'::jsonb) || jsonb_build_object('claim_token', md5($1::varchar)),
		       started_at = COALESCE(t.started_at, NOW()), updated_at = NOW()
		  FROM due WHERE t.id = due.id
		RETURNING t.*`, newClaimToken())
	if err != nil {
		hlog.CtxErrorf(ctx, "task runner: claim batch: %v", err)
		return 0
	}
	// 顺带回收：running 超过执行上限仍未结束的（进程中途死了、写回失败），放回队列
	reclaimStaleRunning(ctx)
	// 一批是一条一条执行的：碰上上游账号正忙的不久等，放回队列另起一次，别让后面的任务跟着等
	ctx = plugin.WithUpstreamQueue(ctx, plugin.UpstreamQueue{MaxWait: taskBatchQueueWait})
	for i := range tasks {
		executeTask(ctx, &tasks[i])
	}
	return len(tasks)
}

// executeTask 执行一条已认领的任务并写回结果。
func executeTask(parent context.Context, t *entity.ProvisionTask) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), taskExecTimeout)
	defer cancel()
	if !renewTaskLease(ctx, t) {
		return
	}

	si := loadInstanceAnyState(ctx, t.ServiceInstanceId)
	if si == nil {
		finishTask(ctx, t, entity.TaskStatusCancelled, nil, "instance not found")
		return
	}
	// 实例已退订：开通/变配都没意义。上游正在改归属的要看到它做完：退订排在后面，这时作废的话退订会插到上游关机、再开机的中间
	if si.Status == repo.ServiceInstanceStatusTerminated && t.Verb != entity.TaskVerbTerminate && !ownerChangeInFlight(t) {
		prev := anyToMap(t.Result)
		if ext, _ := prev["external_id"].(string); t.Verb == entity.TaskVerbProvision && prev["phase"] == "polling" && ext == "" {
			// 上游收了款、机器号还没拿到就退订了：退订动作找不到上游那台，它开出来以后会一直跑着、一直计费，要人去上游退
			alert.Moneyf(ctx, alert.ScenarioProvisionFailed, "实例 %d (order=%d) 开通还没完成就退订了，上游已经收款，请到上游核对并退掉那一台（凭据 %v）",
				si.Id, t.OrderId, prev["provision_ref"])
		}
		finishTask(ctx, t, entity.TaskStatusCancelled, nil, "instance terminated")
		return
	}

	// 规则 3 的另一半：同一台机器有更新、没作废的变配，就作废自己——新的那条已经带着这次的规格
	// （排队时合并过）。否则旧变配在新变配之后才执行（例如它当时正在跑、后来失败重试），
	// 会把上游改回旧规格（复查 S1）。
	if t.Verb == entity.TaskVerbChangePlan {
		if newer := supersededChangePlan(ctx, t); newer > 0 {
			finishTask(ctx, t, entity.TaskStatusCancelled, map[string]any{"superseded_by": newer},
				fmt.Sprintf("被之后的变配任务 #%d 取代（它已带上这次的规格）", newer))
			return
		}
	}

	var (
		result map[string]any
		err    error
		poll   bool
		safe   bool // 渠道声明了这次的开通 / 变配能安全重试（R2h）
	)
	if t.Verb == entity.TaskVerbProvision || t.Verb == entity.TaskVerbChangePlan {
		safe = retrySafeFor(ctx, si, t.Verb)
		// 升级前失败过的不幂等任务（R2e）：老版本不记有没有发到上游，不能安全重试的渠道不再自动重做，直接转待人工
		if !safe && legacyUntrackedAttempt(t) {
			err = fmt.Errorf("%w：%s（上一次失败：%s）", plugin.ErrNeedsManual, legacyUntrackedManualNote, t.LastError)
		} else if !markExecStarted(ctx, t, safe) {
			return
		}
	}
	if t.Verb == entity.TaskVerbProvision {
		ctx = withTaskQueue(ctx, t, safe)
	}
	switch {
	case err != nil:
		// 上面已经决定不执行（R2e）
	case t.Verb == entity.TaskVerbProvision:
		result, poll, err = runProvisionTask(ctx, si, t, safe)
	case t.Verb == entity.TaskVerbSync:
		err = SyncHost(ctx, si)
	case t.Verb == entity.TaskVerbChangePlan:
		specs, _ := anyToMap(t.Request)["specs"].(map[string]any)
		err = DispatchProvisioner(ctx, si, VerbChangePlan, "", specs)
	case t.Verb == entity.TaskVerbSuspend, t.Verb == entity.TaskVerbUnsuspend:
		// 规则 1：本地已经不想要这个动作了（暂停排着队时客户付清了 / 解除暂停排着队时又被停了 /
		// 欠费暂停排着队时欠费已经结清了）就作废
		if why := staleIntent(si, t.Verb, requestString(t, "trigger")); why != "" {
			finishTask(ctx, t, entity.TaskStatusCancelled, nil, why)
			return
		}
		err = DispatchProvisioner(ctx, si, t.Verb, upstreamReasonOf(t), nil)
	case t.Verb == entity.TaskVerbTerminate:
		err = DispatchProvisioner(ctx, si, VerbTerminate, upstreamReasonOf(t), nil)
	case t.Verb == entity.TaskVerbRenew:
		periods := int(anyToInt64(anyToMap(t.Request)["periods"]))
		if periods <= 0 {
			periods = 1
		}
		rctx, note := withRenewNote(ctx)
		err = DispatchProvisioner(rctx, si, VerbRenew, requestString(t, "billing_cycle"),
			map[string]any{"periods": periods, "prev_expires_at": requestString(t, "prev_expires_at")})
		result = renewOutcomeResult(note.out) // 上游原到期日、续了几期（0 = 不用续）记进任务；上游报错的没有
	case t.Verb == entity.TaskVerbTransfer:
		result, poll, err = runOwnerChangeTask(ctx, si, t)
	default:
		err = fmt.Errorf("unknown verb %q", t.Verb)
	}
	// 上游账号正忙、没排到：放回队列，不算失败
	if errors.Is(err, plugin.ErrUpstreamBusy) && requeueBusy(ctx, t, si.Id) {
		return
	}
	// 记下「真发到过上游」（只写 true，不会被后面的失败盖掉）：暂停 / 解除暂停的抵消规则、渠道恢复后的自动重排要用。
	// 开通也记（E2）：通用上游的开通是「下单 + 付款」，上游报错或超时时其实可能已经开出来了，不能再被自动重排下第二单。
	// 开通失败时 result 是 nil（成功才有），这里直接给一份。
	// 这条任务从第 1 次执行起就由记 upstream_called 的版本经手（B1）：自动重排据此区分「确实没发到过上游」和
	// 「升级前失败过、发没发过不知道」。只在第 1 次失败时记——升级前失败过的老任务之后再失败也不会补上。
	if err != nil && t.Attempts == 0 {
		if result == nil {
			result = map[string]any{}
		}
		result["upstream_tracked"] = true
	}
	if err != nil && !errors.Is(err, plugin.ErrUpstreamBusy) && anyToMap(t.Result)["upstream_busy_since"] != nil {
		if result == nil {
			result = map[string]any{}
		}
		result["upstream_busy_since"] = nil // 这次排到了：下回再排队重新计时
	}
	if (lifecycleVerb(t.Verb) || t.Verb == entity.TaskVerbProvision) && err != nil && !notSentUpstream(err) {
		if result == nil {
			result = map[string]any{}
		}
		result["upstream_called"] = true
		// 插件留下了能查回这一单的凭据（上游订单号……）：记进任务，重试时只查回、不重新下单（A2）
		var refErr *plugin.ProvisionRefError
		if errors.As(err, &refErr) && len(refErr.Ref) > 0 {
			result["provision_ref"] = refErr.Ref
		}
	}
	// 上游那一步已经做完（成功、失败或到点），下面全是写库：用不跟执行上限一起到点的 ctx（E7）
	wctx, wcancel := writebackCtx(ctx)
	defer wcancel()

	// 轮询超时按一次失败计：走下面的失败分支（次数 +1、照常退避、用尽转待人工且只告警一次）。
	// 以前这里 finishTask(failed) 不加次数、next_run_at 仍是 30 秒后，执行器每轮都重新认领、
	// 每轮都告警「重试耗尽」，永远停不下来。result 里的 phase=polling / external_id 原样保留，
	// 之后的自动重试和手动重试都只查进度（runProvisionTask 开头），不会再下一次开通单。
	if err == nil && poll && time.Since(pollingStartedAt(t, result)) > taskPollTimeout {
		err = errPollTimeout
		if t.Verb == entity.TaskVerbTransfer {
			err = errOwnerChangeTimeout
		}
	}

	switch {
	case err == nil && poll:
		// 渠道异步执行中：不计失败次数，固定间隔再来
		if tag, e := globals.DB.Pool.Exec(wctx, `
			UPDATE provision_tasks SET status = 'polling', next_run_at = NOW() + make_interval(secs => $2),
			       result = COALESCE(result,'{}'::jsonb) || $3::jsonb, locked_by = '', updated_at = NOW()
			 WHERE id = $1 AND status = 'running' AND locked_by = $4`, t.Id, int(taskPollInterval.Seconds()), jsonOrEmpty(result), t.LockedBy); e != nil {
			hlog.CtxWarnf(wctx, "task %d: mark polling: %v", t.Id, e)
		} else if tag.RowsAffected() != 1 {
			hlog.CtxWarnf(wctx, "task %d: mark polling: 认领已失效，结果没写回", t.Id)
		}
	case errors.Is(err, errRenewInstanceGone):
		finishTask(wctx, t, entity.TaskStatusCancelled, result, err.Error())
	case err == nil && t.Verb == entity.TaskVerbProvision:
		finishProvisioned(wctx, t, si.Id, result)
	case err == nil:
		finishTask(wctx, t, entity.TaskStatusSucceeded, result, "")
		if t.Verb == entity.TaskVerbTerminate {
			TerminateResolved(wctx, si.Id)
		}
	default:
		attempts := t.Attempts + 1
		// 插件判断要人处理的（读不到上游到期日、要续的期数超上限……）不再自动重试，直接转待人工
		if errors.Is(err, plugin.ErrNeedsManual) && attempts < t.MaxAttempts {
			attempts = t.MaxAttempts
		}
		// 不幂等的动作发到过上游（A2）：还没进入轮询的开通（通用上游是「下单 + 付款」）、变配（转售渠道是「下升配单 +
		// 付款」）这一次已经发出去了、没拿到结果，上游可能已经办成了。以前照常按 1/5/15/60 分钟退避重试，重试又下一单、
		// 再付一次款。现在不再自动重做，直接转待人工并告警；插件留下了查回凭据的开通（provision_ref）除外——重试只查回。
		// 已经有更新的变配排着的也除外：新的那条带着这次的规格、按上游当时的配置去改，这次办没办成都不影响结果，
		// 这条下次执行时按「被取代」作废（见上面 supersededChangePlan）。
		// 渠道声明了能安全重试的也除外（R2h）：重做能认出上一次已经建的 / 只是再设一遍同样的规格，照常退避重试。
		sentNonIdempotent := result["upstream_called"] == true && nonIdempotentAttempt(t) && result["provision_ref"] == nil && !safe
		if sentNonIdempotent && t.Verb == entity.TaskVerbChangePlan && supersededChangePlan(wctx, t) > 0 {
			sentNonIdempotent = false
		}
		if sentNonIdempotent && attempts < t.MaxAttempts {
			attempts = t.MaxAttempts
			err = fmt.Errorf("%s: %w", sentUpstreamManualNote, err)
		}
		final := attempts >= t.MaxAttempts
		next := time.Now().Add(taskBackoff(attempts))
		// result 只合并不覆盖：轮询超时时要留下本轮的查询时间，phase / external_id 保持原样
		if tag, e := globals.DB.Pool.Exec(wctx, `
			UPDATE provision_tasks
			   SET status = 'failed', attempts = $2, last_error = $3, next_run_at = $4,
			       finished_at = CASE WHEN $5 THEN NOW() ELSE NULL END,
			       result = COALESCE(result,'{}'::jsonb) || $6::jsonb, locked_by = '', updated_at = NOW()
			 WHERE id = $1 AND status = 'running' AND locked_by = $7`, t.Id, attempts, truncateErr(err.Error()), next, final, jsonOrEmpty(result), t.LockedBy); e != nil {
			hlog.CtxWarnf(wctx, "task %d: mark failed: %v", t.Id, e)
		} else if tag.RowsAffected() != 1 {
			// 认领已失效（被回收后由别的执行者接手）：结果以接手的那次为准，这里不再记次数、不告警
			hlog.CtxWarnf(wctx, "task %d (%s si=%d): 认领已失效，这次的失败没写回: %v", t.Id, t.Verb, si.Id, err)
			return
		}
		hlog.CtxErrorf(wctx, "task %d (%s si=%d) attempt %d/%d failed: %v", t.Id, t.Verb, si.Id, attempts, t.MaxAttempts, err)
		switch t.Verb {
		case entity.TaskVerbProvision:
			setHostProvision(wctx, si.Id, entity.ProvisionStatusFailed, err.Error())
			if final {
				onProvisionFinalFailure(wctx, si, t, err.Error())
			}
		default:
			if t.Verb == entity.TaskVerbTerminate {
				markTerminateFailed(wctx, si.Id, err)
			}
			// 生命周期动作重试用尽都要有人知道（以前只有续费同步、变配会报）
			if final && lifecycleVerb(t.Verb) {
				alertFinalFailure(wctx, si, t, err)
			} else if attempts == 1 && lifecycleVerb(t.Verb) {
				// 排队异步做的任务（结清后解除暂停、后台改配置……）第一次失败：与当场失败同一口径，
				// 解除暂停、变配、续费同步马上告警。当场失败落的任务从第 1 次开始，走不到这里，不会重复报。
				alertInlineFailure(wctx, si, syncRequestOf(t), t.Id, err)
			}
		}
	}
}

// sentUpstreamManualNote 不幂等的动作发到过上游、没拿到结果，转待人工时写进 last_error / 告警的说明（A2）。
const sentUpstreamManualNote = "已发到上游但没拿到结果，上游可能已经办成，不自动重试，请到上游核对后再手动重试或关闭"

// errReclaimedInFlight 回收「执行中」的不幂等任务时写进 last_error / 告警的原因（A2）。
const errReclaimedInFlight = "执行中断（服务重启或结果没保存），可能已发到上游，上游可能已经办成，不自动重试，请到上游核对后再手动重试或关闭"

// reclaimStaleRunning 回收执行超时的「执行中」任务（进程中途死了、写回失败）。
//
// 大多数放回队列重做；不幂等、而且可能执行到一半的开通 / 变配，可能已经在上游下了单、付了款——以前也放回队列，
// 重做又下一单（复核 A2、边角 #6）。现在直接转待人工（记 upstream_called、次数拉满）并告警。「可能执行到一半」：
//   - 这次认领开始执行过（result.exec_token 是这次的令牌，见 markExecStarted）；
//   - 或者不是新版本执行器认领的（result.claim_token 不是这次的令牌，R2f / R2g）：升级那一刻老进程正在执行的任务
//     （老版本不记 exec_token，执行没执行不知道），当场同步的占位任务（落占位以后马上就去上游）。
//
// 新版本执行器整批认领、还没轮到执行的照旧放回队列。留下了查回凭据的开通（provision_ref）照旧放回队列：重做只查回。
// 这次是按「渠道能安全重试」执行的（result.retry_safe，R2h）也放回队列；老进程认领的没记过这个，一律按不能处理。
func reclaimStaleRunning(ctx context.Context) {
	rows, err := globals.DB.Pool.Query(ctx, `
		UPDATE provision_tasks SET
		       status = CASE WHEN `+inFlightNonIdempotentSQL+` THEN 'failed' ELSE 'queued' END,
		       attempts = CASE WHEN `+inFlightNonIdempotentSQL+` THEN GREATEST(attempts + 1, max_attempts) ELSE attempts END,
		       last_error = CASE WHEN `+inFlightNonIdempotentSQL+` THEN $2 ELSE last_error END,
		       finished_at = CASE WHEN `+inFlightNonIdempotentSQL+` THEN NOW() ELSE finished_at END,
		       result = CASE WHEN `+inFlightNonIdempotentSQL+`
		                     THEN COALESCE(result, '{}'::jsonb) || '{"upstream_called": true}'::jsonb ELSE result END,
		       locked_by = '', updated_at = NOW()
		 WHERE status = 'running' AND locked_at < NOW() - make_interval(mins => $1)
		RETURNING id, service_instance_id, verb, order_id, status = 'failed'`,
		int(taskExecTimeout.Minutes())+2, errReclaimedInFlight)
	if err != nil {
		hlog.CtxWarnf(ctx, "task runner: requeue stale running: %v", err)
		return
	}
	var manual []entity.ProvisionTask
	for rows.Next() {
		var (
			t      entity.ProvisionTask
			failed bool
		)
		if err := rows.Scan(&t.Id, &t.ServiceInstanceId, &t.Verb, &t.OrderId, &failed); err == nil && failed {
			manual = append(manual, t)
		}
	}
	rows.Close()
	for i := range manual {
		t := &manual[i]
		si := loadInstanceAnyState(ctx, t.ServiceInstanceId)
		if si == nil {
			continue
		}
		hlog.CtxErrorf(ctx, "task %d (%s si=%d): %s", t.Id, t.Verb, si.Id, errReclaimedInFlight)
		if t.Verb == entity.TaskVerbProvision {
			setHostProvision(ctx, si.Id, entity.ProvisionStatusFailed, errReclaimedInFlight)
			onProvisionFinalFailure(ctx, si, t, errReclaimedInFlight)
		} else {
			alertFinalFailure(ctx, si, t, errors.New(errReclaimedInFlight))
		}
	}
}

// inFlightNonIdempotentSQL 回收时用：这条「执行中」的任务是不幂等的开通 / 变配，渠道没声明能安全重试，
// 而且这次认领可能已经开始执行（见 reclaimStaleRunning）。
const inFlightNonIdempotentSQL = `(locked_by <> ''
	  AND (COALESCE(result->>'exec_token', '') = md5(locked_by) OR COALESCE(result->>'claim_token', '') <> md5(locked_by))
	  AND COALESCE(result->>'retry_safe', '') <> 'true'
	  AND ` + nonIdempotentTaskSQL + `)`

// nonIdempotentTaskSQL 这条任务下一次执行在上游是不是不幂等的（A2 / B1 / C7，和 nonIdempotentAttempt 同一口径）：
// 变配；开通——轮询中、而且有机器号的只查进度，留下了查回凭据的只查回，其余都是重新下单。
// 不带表别名，调用处按需要套（requeue 那边是 t.）。
const nonIdempotentTaskSQL = `(verb = 'changeplan' OR (verb = 'provision' AND result->'provision_ref' IS NULL
	  AND NOT (COALESCE(result->>'phase', '') = 'polling' AND COALESCE(result->>'external_id', '') <> '')))`

// nonIdempotentAttempt 这条任务这一次做的动作在上游是不是不幂等的（A2、E1 同一分类）：还没进入轮询的开通、变配。
// 轮询中的开通只查进度；暂停、解除暂停、退订在上游只是置状态 / 释放；续费同步重试前先读上游到期日、只补差，都算幂等。
// 轮询中但没有机器号的开通不算轮询（C7）：runProvisionTask 不会去查进度，以前会重新下单，现在转待人工。
func nonIdempotentAttempt(t *entity.ProvisionTask) bool {
	switch t.Verb {
	case entity.TaskVerbChangePlan:
		return true
	case entity.TaskVerbProvision:
		prev := anyToMap(t.Result)
		ext, _ := prev["external_id"].(string)
		return prev["phase"] != "polling" || ext == ""
	}
	return false
}

// resetPollingWindowSQL 手动重试时用的 result 表达式：还在轮询阶段的任务重新给一个 30 分钟的轮询窗口
// （改 polling_since，不动 phase / external_id——重试照样只查进度，不重新开通）；其他任务只把排队的计时清掉（见 requeueBusy）。
const resetPollingWindowSQL = `CASE WHEN result->>'phase' = 'polling'
		            THEN result || jsonb_build_object('polling_since', NOW())
		            ELSE result - 'upstream_busy_since' END`

// supersededChangePlan 同一台机器上 id 更大、没作废的变配任务（有就返回它的 id）。
func supersededChangePlan(ctx context.Context, t *entity.ProvisionTask) int64 {
	var id int64
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT id FROM provision_tasks
		 WHERE service_instance_id = $1 AND verb = 'changeplan' AND id > $2 AND status <> 'cancelled'
		 ORDER BY id DESC LIMIT 1`, t.ServiceInstanceId, t.Id).Scan(&id)
	return id
}

// errPollTimeout 异步开通轮询超时（按一次失败计）。
var errPollTimeout = errors.New("渠道开通超过 30 分钟仍未就绪")

// pollingStartedAt 本轮轮询从什么时候开始算：result.polling_since（进入轮询 / 手动重试时写），
// 本轮结果优先、库里的次之；升级前就在轮询的老任务没有这个键，退回 started_at。
// 不直接用 started_at：开通前几次失败花掉的时间不该算进轮询的 30 分钟，手动重试也要重新给一个窗口。
func pollingStartedAt(t *entity.ProvisionTask, result map[string]any) time.Time {
	for _, m := range []map[string]any{result, anyToMap(t.Result)} {
		if s, _ := m["polling_since"].(string); s != "" {
			if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
				return ts
			}
		}
	}
	return time.Time(t.StartedAt)
}

func reason(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func onProvisionFinalFailure(ctx context.Context, si *entity.ServiceInstance, t *entity.ProvisionTask, reason string) {
	alert.Moneyf(ctx, alert.ScenarioProvisionFailed,
		"实例 %d (order=%d) 开通任务 %d 重试耗尽，实例停在待开通，需人工重试或手工激活: %s",
		si.Id, t.OrderId, t.Id, reason)
}

// finishTask 按认领令牌写回结束状态（renew-01）：认领已失效的不写，结果以接手的那次为准。
func finishTask(ctx context.Context, t *entity.ProvisionTask, status string, result map[string]any, errMsg string) {
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks
		   SET status = $2::text, attempts = attempts + CASE WHEN $2::text = 'succeeded' THEN 1 ELSE 0 END,
		       result = COALESCE(result,'{}'::jsonb) || $3::jsonb, last_error = $4,
		       finished_at = NOW(), locked_by = '', updated_at = NOW()
		 WHERE id = $1 AND status = 'running' AND locked_by = $5`, t.Id, status, jsonOrEmpty(result), truncateErr(errMsg), t.LockedBy)
	if err != nil {
		hlog.CtxWarnf(ctx, "task %d: finish(%s): %v", t.Id, status, err)
	} else if tag.RowsAffected() != 1 {
		hlog.CtxWarnf(ctx, "task %d: finish(%s): 认领已失效，结果没写回", t.Id, status)
	}
}

// renewTaskLease 执行前按认领令牌续一次租：locked_at 改成开始执行的时刻（renew-01）。
// 执行器整批认领、一条一条执行，排在后面的任务轮到时可能已被当成残留回收（认领超过 12 分钟）、
// 又被别的一轮认领执行；这时库里的 locked_by 已不是这次认领的令牌，续不上就不执行——
// 以前照样执行，续费同步两边并发、上游被续两期，开通在通用上游开出第二台。
// 续上以后回收阈值从开始执行算起，「执行上限 10 分钟 < 回收阈值 12 分钟」才成立。
//
// 开通 / 变配真要发到上游之前另记 exec_token（markExecStarted）。
func renewTaskLease(ctx context.Context, t *entity.ProvisionTask) bool {
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks SET locked_at = NOW(), updated_at = NOW()
		 WHERE id = $1 AND status = 'running' AND locked_by = $2`, t.Id, t.LockedBy)
	if err != nil {
		hlog.CtxWarnf(ctx, "task %d: renew lease: %v", t.Id, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		hlog.CtxInfof(ctx, "task %d (%s si=%d): 认领已失效（已被回收或由别的执行者接手），这次不执行", t.Id, t.Verb, t.ServiceInstanceId)
		return false
	}
	return true
}

func jsonOrEmpty(m map[string]any) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := sonic.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func requestString(t *entity.ProvisionTask, key string) string {
	s, _ := anyToMap(t.Request)[key].(string)
	return s
}

// loadInstanceAnyState 不过滤软删读整行（终止任务面对的就是已软删的实例）。
func loadInstanceAnyState(ctx context.Context, id int64) *entity.ServiceInstance {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM service_instances WHERE id = $1`, id)
	if err != nil {
		return nil
	}
	si, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.ServiceInstance])
	if err != nil {
		return nil
	}
	return &si
}

// runProvisionTask 执行开通：调渠道 → 写主机行 → 激活实例。
// 返回 poll=true 表示渠道异步执行中，任务应进入 polling。
// safe：渠道声明了开通能安全重试（R2h），见 retrySafeFor。
func runProvisionTask(ctx context.Context, si *entity.ServiceInstance, t *entity.ProvisionTask, safe bool) (map[string]any, bool, error) {
	// polling 阶段：上一轮已把渠道资源建出来（result.phase=polling），这轮只查进度
	if prev := anyToMap(t.Result); prev["phase"] == "polling" {
		if ext, _ := prev["external_id"].(string); ext != "" {
			return pollProvision(ctx, si, t, ext)
		}
		// 上一次上游回了「开通中」却没给机器号（C7）：上游那边多半已经在开了，查不了进度，也不能重新下单。
		// 渠道声明了开通能安全重试的（按实例编号认得出上一次建的）照常再调一次开通，拿回机器号（R2h）
		if anyToMap(prev["provision_ref"]) == nil && !safe {
			return nil, false, fmt.Errorf("%w：上一次开通时，上游返回「开通中」却没有机器号，查不了进度，请到上游核对", plugin.ErrNeedsManual)
		}
	}
	setHostProvision(ctx, si.Id, entity.ProvisionStatusProvisioning, "")
	// 上一次开通已经在上游下了单、留下了凭据（result.provision_ref，A2）：只按凭据查回，不重新下单
	res, ptype, endpointID, skipped, err := provisionRemote(ctx, si, t.OrderId, anyToMap(anyToMap(t.Result)["provision_ref"]))
	if err != nil {
		// 上游收了款、机器还没建出来：不算失败，隔一会儿按凭据再查
		if ref, ok := pendingRef(err); ok {
			result := map[string]any{"phase": "polling", "provision_ref": ref, "upstream_called": true, "upstream_tracked": true,
				"polled_at": time.Now().Format(time.RFC3339)}
			if anyToMap(t.Result)["phase"] != "polling" {
				result["polling_since"] = time.Now().Format(time.RFC3339Nano)
			}
			return result, true, nil
		}
		return nil, false, err
	}
	if skipped {
		// 没有渠道（manual/未启用）：留给管理员手工激活；商品标了 auto_provision 的直接激活
		if productAutoProvision(ctx, si.ProductId) {
			activateInstance(ctx, si, t.OrderId, "purchase")
			setHostProvision(ctx, si.Id, entity.ProvisionStatusNone, "")
			return map[string]any{"skipped": true, "auto_activated": true}, false, nil
		}
		setHostProvision(ctx, si.Id, entity.ProvisionStatusNone, "无开通渠道，等待手工激活")
		return map[string]any{"skipped": true}, false, nil
	}
	// 已经在上游开出来了，下面是收尾：写库用不跟执行上限一起到点的 ctx（E7）。上游可能正好在执行上限边上才回，
	// 这时还用原来的 ctx，主机行、激活全都写不进去，任务停在「执行中」被回收、再去上游开一台。
	wctx, wcancel := writebackCtx(ctx)
	defer wcancel()
	result := map[string]any{
		"external_id": res.ExternalID,
		"status":      res.Status,
		"access":      protectAccessInfo(wctx, plugin.NormalizeAccess(res.AccessInfo)),
	}
	RecordUpstreamExpiry(wctx, si.Id, res.UpstreamExpiry, entity.UpstreamExpiryFromProvision)
	pp, _ := globals.ProvisionerPluginForExisting(wctx, ptype, endpointID) // 已经发到上游了，后面是收尾
	_, canPoll := pp.(plugin.ProvisionPoller)
	if res.Status == "provisioning" && canPoll {
		writeHostFromProvision(wctx, si, ptype, endpointID, res, entity.ProvisionStatusProvisioning)
		result["phase"] = "polling"
		if anyToMap(t.Result)["phase"] != "polling" { // 已经在等的（刚拿到机器号）接着原来的时间算，一共就等 taskPollTimeout
			result["polling_since"] = time.Now().Format(time.RFC3339Nano)
		}
		return result, true, nil
	}
	writeHostFromProvision(wctx, si, ptype, endpointID, res, entity.ProvisionStatusActive)
	activateInstance(wctx, si, t.OrderId, "purchase")
	// 尽力补一次主机信息（PVE 开通时没有 IP）：这是再调一次上游，用原来的 ctx（已经到点就不补了）
	if d, ok := pp.(plugin.InstanceDescriber); ok {
		if info, e := d.Describe(ctx, plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: res.ExternalID}); e == nil && info != nil {
			applyInfoToHost(wctx, si.Id, info)
			RecordUpstreamExpiry(wctx, si.Id, info.UpstreamExpiry, entity.UpstreamExpiryFromProvision)
		}
	}
	return result, false, nil
}

// pendingRef 上游收了款、还没建出机器（plugin.ErrProvisionPending）：返回查回凭据。没带凭据的不算，照常按失败处理。
func pendingRef(err error) (map[string]any, bool) {
	var refErr *plugin.ProvisionRefError
	if errors.Is(err, plugin.ErrProvisionPending) && errors.As(err, &refErr) && len(refErr.Ref) > 0 {
		return refErr.Ref, true
	}
	return nil, false
}

// pollProvision 异步开通的进度查询。
func pollProvision(ctx context.Context, si *entity.ServiceInstance, t *entity.ProvisionTask, externalID string) (map[string]any, bool, error) {
	name, _, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return nil, false, errors.New("poll: provisioner unresolved")
	}
	// 渠道用不了时返回带「开通渠道不可用：」前缀的原因（与开通、生命周期同步同一句式）：
	// 以前这里是 "poll: provisioner disabled"，渠道恢复后自动重排认不出它，只能手动重试（复查「以后再说」第 3 条）
	// 开通已经发到上游、正在等它开好：这是收尾，不看授权（Q71，只挡新开通）
	pp, perr := globals.ProvisionerForExisting(ctx, name, endpointID)
	if perr != nil {
		return nil, false, perr
	}
	poller, can := pp.(plugin.ProvisionPoller)
	if !can {
		activateInstance(ctx, si, t.OrderId, "purchase")
		setHostProvision(ctx, si.Id, entity.ProvisionStatusActive, "")
		return map[string]any{"polled": false}, false, nil
	}
	ref := plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID}
	done, info, err := poller.ProvisionProgress(ctx, ref)
	if err != nil {
		return nil, false, err
	}
	if !done {
		return map[string]any{"phase": "polling", "polled_at": time.Now().Format(time.RFC3339)}, true, nil
	}
	// 上游开好了，下面是收尾写库：用不跟执行上限一起到点的 ctx（E7）
	wctx, wcancel := writebackCtx(ctx)
	defer wcancel()
	setHostProvision(wctx, si.Id, entity.ProvisionStatusActive, "")
	if info != nil {
		applyInfoToHost(wctx, si.Id, info)
		RecordUpstreamExpiry(wctx, si.Id, info.UpstreamExpiry, entity.UpstreamExpiryFromProvision)
	}
	activateInstance(wctx, si, t.OrderId, "purchase")
	return map[string]any{"phase": "done", "ready": true}, false, nil
}

// activateInstance 待开通 → 运行中（CAS），并发 service.activated。
// 已是运行中/其他状态时不动（幂等）。
func activateInstance(ctx context.Context, si *entity.ServiceInstance, orderID int64, changeType string) bool {
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances SET status = $2, updated_at = NOW()
		 WHERE id = $1 AND status = $3 AND deleted_at IS NULL`,
		si.Id, repo.ServiceInstanceStatusActive, repo.ServiceInstanceStatusPending)
	if err != nil {
		hlog.CtxErrorf(ctx, "activate instance %d: %v", si.Id, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		return false
	}
	if fresh := repo.NewServiceInstanceRepo().FindByID(ctx, si.Id); fresh != nil {
		si = fresh
	}
	publishServiceEvent(ctx, si, orderID, changeType)
	hlog.CtxInfof(ctx, "instance %d activated (order=%d)", si.Id, orderID)
	return true
}

func productAutoProvision(ctx context.Context, productID int64) bool {
	// 已付款的单照样按商品的自动开通设置走，商品付款前后被删也一样
	p := repo.NewProductRepo().FindByIDIncludingDeleted(ctx, productID)
	return p != nil && p.AutoProvision
}

// SyncHost 「拉取信息」：调 InstanceDescriber 回写主机行；没实现的渠道退回 QueryStatus 只更新电源态。
func SyncHost(ctx context.Context, si *entity.ServiceInstance) error {
	name, externalID, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return errors.New("实例没有远端资源")
	}
	pp, enabled := globals.ProvisionerPluginForExisting(ctx, name, endpointID)
	if !enabled {
		return errors.New("开通渠道未启用")
	}
	ref := plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID}
	if d, can := pp.(plugin.InstanceDescriber); can {
		info, err := d.Describe(ctx, ref)
		if err != nil {
			return err
		}
		applyInfoToHost(ctx, si.Id, info)
		if info != nil {
			RecordUpstreamExpiry(ctx, si.Id, info.UpstreamExpiry, entity.UpstreamExpiryFromPull)
		}
		if pl, can := pp.(plugin.PanelLinker); can {
			if u, e := pl.PanelURL(ctx, ref); e == nil && u != "" {
				_ = upsertHost(ctx, si.Id, hostPatch{PanelUrl: &u})
			}
		}
		return nil
	}
	st, err := pp.QueryStatus(ctx, ref)
	if err != nil {
		return err
	}
	// 没有 Describe 的转售渠道（Smart 对接 Smart）查状态时顺带回上游到期
	RecordUpstreamExpiry(ctx, si.Id, st.UpstreamExpiry, entity.UpstreamExpiryFromPull)
	ps := powerFromStatus(st.Status)
	return upsertHost(ctx, si.Id, hostPatch{PowerStatus: &ps, TouchSynced: true})
}

// powerFromStatus ResourceStatus.Status → 电源态。
func powerFromStatus(s string) string {
	switch s {
	case "running", "on":
		return plugin.PowerOn
	case "stopped", "off", "suspended":
		return plugin.PowerOff
	case "paused":
		return plugin.PowerPaused
	case "rescue":
		return plugin.PowerRescue
	case "operating", "task":
		return plugin.PowerOperating
	}
	return plugin.PowerUnknown
}

// ListTasks 实例的任务列表（新→旧）。
func ListTasks(ctx context.Context, siID int64, page, limit int) ([]entity.ProvisionTask, int64) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1`, siID).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT * FROM provision_tasks WHERE service_instance_id = $1
		 ORDER BY id DESC LIMIT $2 OFFSET $3`, siID, limit, (page-1)*limit)
	if err != nil {
		return nil, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.ProvisionTask])
	if err != nil {
		return nil, total
	}
	return list, total
}

// RetryProvision 管理端「重试开通」：把最近一条 provision 任务的次数清零重排，
// 没有任务则新建一条。
func RetryProvision(ctx context.Context, si *entity.ServiceInstance, actor TaskActor) (int64, error) {
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		UPDATE provision_tasks
		   SET status = 'queued', attempts = 0, next_run_at = NOW(), last_error = '', finished_at = NULL,
		       result = `+resetPollingWindowSQL+`,
		       actor_type = $2, actor_id = $3, updated_at = NOW()
		 WHERE id = (SELECT id FROM provision_tasks
		              WHERE service_instance_id = $1 AND verb = 'provision' AND status IN ('failed','cancelled','polling')
		              ORDER BY id DESC LIMIT 1)
		 RETURNING id`, si.Id, actor.Type, actor.ID).Scan(&id)
	if err == nil && id > 0 {
		setHostProvision(ctx, si.Id, entity.ProvisionStatusQueued, "")
		kickTask(id)
		return id, nil
	}
	// 没有可重排的：看有没有正在跑的，有就别重复排
	var running int
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM provision_tasks
		 WHERE service_instance_id = $1 AND verb = 'provision' AND status IN ('queued','running')`, si.Id).Scan(&running)
	if running > 0 {
		return 0, errors.New("已有开通任务在执行中")
	}
	orderID := purchaseOrderIDOf(ctx, si.Id)
	return EnqueueTask(ctx, si, entity.TaskVerbProvision, orderID, actor, nil, 0)
}

// purchaseOrderIDOf 反查购买订单（order_items.service_instance_id + type new）。
func purchaseOrderIDOf(ctx context.Context, siID int64) int64 {
	var id int64
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT order_id FROM order_items
		 WHERE service_instance_id = $1 AND (type = 'new' OR type = '')
		 ORDER BY id ASC LIMIT 1`, siID).Scan(&id)
	return id
}

// hasRealProvisioner 商品是否配置了远端开通渠道（provisioner_type 非空、非 manual）。
// 没有的实例不进任务队列：auto_provision 的直接激活，否则停在待开通等人工。
//
// 配了渠道但现在用不了（插件未启用、接入点停用 / 不存在 / 与商品的插件不一致）也算「有」：
// 照样进任务队列，由任务按开通失败处理（provisionRemote 返回原因，退避重试，用尽转待人工）。
// 以前这里连「能不能用」一起判，用不了就当成没有渠道直接激活——实例显示运行中，上游什么都没开。
func hasRealProvisioner(ctx context.Context, productID int64) bool {
	ptype, _, _ := productProvisioner(ctx, productID)
	return ptype != "" && ptype != "manual"
}
