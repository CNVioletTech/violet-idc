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
//   - 开通成功才把实例翻成 status=1 并发 service.activated。
//
// 订单认领（provisioned_at）职责不变：它只保证「一单只建一次实例」，
// 远端开通的幂等由插件自己的按 InstanceNo 查重保证。

import (
	"context"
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
)

const (
	taskDefaultMaxAttempts = 5
	taskExecTimeout        = 10 * time.Minute
	taskPollInterval       = 30 * time.Second
	taskPollTimeout        = 30 * time.Minute
	taskClaimBatch         = 20
)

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
// 进程中途死掉留下的 running 会被 RunProvisionTasks 在执行上限过后放回队列，不会一直挡着。
const noOtherRunningSQL = `NOT EXISTS (SELECT 1 FROM provision_tasks o
	                WHERE o.service_instance_id = provision_tasks.service_instance_id
	                  AND o.status = 'running' AND o.id <> provision_tasks.id)`

// claimTask 认领一条到期任务（按 id）；抢不到返回 nil。
func claimTask(ctx context.Context, id int64) *entity.ProvisionTask {
	rows, err := globals.DB.Pool.Query(ctx, `
		UPDATE provision_tasks
		   SET status = 'running', locked_by = $2, locked_at = NOW(),
		       started_at = COALESCE(started_at, NOW()), updated_at = NOW()
		 WHERE id = $1
		   AND status IN ('queued', 'failed', 'polling')
		   AND (next_run_at IS NULL OR next_run_at <= NOW())
		   AND attempts < max_attempts
		   AND `+noOtherRunningSQL+`
		 RETURNING *`, id, taskWorkerID)
	if err != nil {
		hlog.CtxWarnf(ctx, "task: claim %d: %v", id, err)
		return nil
	}
	t, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.ProvisionTask])
	if err != nil {
		return nil
	}
	return &t
}

// RunProvisionTasks 认领一批到期任务并执行（cron 每分钟调用）。
// 返回处理条数。多副本安全：SKIP LOCKED + 状态 CAS。
func RunProvisionTasks(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `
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
		       started_at = COALESCE(t.started_at, NOW()), updated_at = NOW()
		  FROM due WHERE t.id = due.id
		RETURNING t.*`, taskWorkerID)
	if err != nil {
		hlog.CtxErrorf(ctx, "task runner: claim batch: %v", err)
		return 0
	}
	tasks, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.ProvisionTask])
	if err != nil {
		hlog.CtxErrorf(ctx, "task runner: scan batch: %v", err)
		return 0
	}
	// 顺带回收：running 超过执行上限仍未结束的（进程中途死了），放回队列
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks SET status = 'queued', locked_by = '', updated_at = NOW()
		 WHERE status = 'running' AND locked_at < NOW() - make_interval(mins => $1)`,
		int(taskExecTimeout.Minutes())+2); err != nil {
		hlog.CtxWarnf(ctx, "task runner: requeue stale running: %v", err)
	}
	for i := range tasks {
		executeTask(ctx, &tasks[i])
	}
	return len(tasks)
}

// executeTask 执行一条已认领的任务并写回结果。
func executeTask(parent context.Context, t *entity.ProvisionTask) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), taskExecTimeout)
	defer cancel()

	si := loadInstanceAnyState(ctx, t.ServiceInstanceId)
	if si == nil {
		finishTask(ctx, t, entity.TaskStatusCancelled, nil, "instance not found")
		return
	}
	// 实例已退订：开通/变配都没意义
	if si.Status == repo.ServiceInstanceStatusTerminated && t.Verb != entity.TaskVerbTerminate {
		finishTask(ctx, t, entity.TaskStatusCancelled, nil, "instance terminated")
		return
	}

	var (
		result map[string]any
		err    error
		poll   bool
	)
	switch t.Verb {
	case entity.TaskVerbProvision:
		result, poll, err = runProvisionTask(ctx, si, t)
	case entity.TaskVerbSync:
		err = SyncHost(ctx, si)
	case entity.TaskVerbChangePlan:
		// 规则 3 的另一半：同一台机器有更新、没作废的变配，就作废自己——新的那条已经带着这次的规格
		// （排队时合并过）。否则旧变配在新变配之后才执行（例如它当时正在跑、后来失败重试），
		// 会把上游改回旧规格（复查 S1）。
		if newer := supersededChangePlan(ctx, t); newer > 0 {
			finishTask(ctx, t, entity.TaskStatusCancelled, map[string]any{"superseded_by": newer},
				fmt.Sprintf("被之后的变配任务 #%d 取代（它已带上这次的规格）", newer))
			return
		}
		specs, _ := anyToMap(t.Request)["specs"].(map[string]any)
		err = DispatchProvisioner(ctx, si, VerbChangePlan, "", specs)
	case entity.TaskVerbSuspend, entity.TaskVerbUnsuspend:
		// 规则 1：本地已经不想要这个动作了（暂停排着队时客户付清了 / 解除暂停排着队时又被停了）就作废
		if why := staleIntent(si, t.Verb); why != "" {
			finishTask(ctx, t, entity.TaskStatusCancelled, nil, why)
			return
		}
		err = DispatchProvisioner(ctx, si, t.Verb, requestString(t, "reason"), nil)
	case entity.TaskVerbTerminate:
		err = DispatchProvisioner(ctx, si, VerbTerminate, requestString(t, "reason"), nil)
	case entity.TaskVerbRenew:
		periods := int(anyToInt64(anyToMap(t.Request)["periods"]))
		if periods <= 0 {
			periods = 1
		}
		rctx, note := withRenewNote(ctx)
		err = DispatchProvisioner(rctx, si, VerbRenew, requestString(t, "billing_cycle"),
			map[string]any{"periods": periods, "prev_expires_at": requestString(t, "prev_expires_at")})
		if err == nil {
			result = renewOutcomeResult(note.out) // 上游原到期日、续了几期（0 = 不用续）记进任务
		}
	default:
		err = fmt.Errorf("unknown verb %q", t.Verb)
	}
	// 生命周期任务记下「真发到过上游」：暂停 / 解除暂停的抵消规则要用（只写 true，不会被后面的失败盖掉）
	if lifecycleVerb(t.Verb) && err != nil && !notSentUpstream(err) {
		result = map[string]any{"upstream_called": true}
	}

	// 轮询超时按一次失败计：走下面的失败分支（次数 +1、照常退避、用尽转待人工且只告警一次）。
	// 以前这里 finishTask(failed) 不加次数、next_run_at 仍是 30 秒后，执行器每轮都重新认领、
	// 每轮都告警「重试耗尽」，永远停不下来。result 里的 phase=polling / external_id 原样保留，
	// 之后的自动重试和手动重试都只查进度（runProvisionTask 开头），不会再下一次开通单。
	if err == nil && poll && time.Since(pollingStartedAt(t, result)) > taskPollTimeout {
		err = errPollTimeout
	}

	switch {
	case err == nil && poll:
		// 渠道异步执行中：不计失败次数，固定间隔再来
		if _, e := globals.DB.Pool.Exec(ctx, `
			UPDATE provision_tasks SET status = 'polling', next_run_at = NOW() + make_interval(secs => $2),
			       result = COALESCE(result,'{}'::jsonb) || $3::jsonb, locked_by = '', updated_at = NOW()
			 WHERE id = $1`, t.Id, int(taskPollInterval.Seconds()), jsonOrEmpty(result)); e != nil {
			hlog.CtxWarnf(ctx, "task %d: mark polling: %v", t.Id, e)
		}
	case err == nil:
		finishTask(ctx, t, entity.TaskStatusSucceeded, result, "")
		if t.Verb == entity.TaskVerbTerminate {
			TerminateResolved(ctx, si.Id)
		}
	default:
		attempts := t.Attempts + 1
		// 插件判断要人处理的（读不到上游到期日、要续的期数超上限……）不再自动重试，直接转待人工
		if errors.Is(err, plugin.ErrNeedsManual) && attempts < t.MaxAttempts {
			attempts = t.MaxAttempts
		}
		final := attempts >= t.MaxAttempts
		next := time.Now().Add(taskBackoff(attempts))
		// result 只合并不覆盖：轮询超时时要留下本轮的查询时间，phase / external_id 保持原样
		if _, e := globals.DB.Pool.Exec(ctx, `
			UPDATE provision_tasks
			   SET status = 'failed', attempts = $2, last_error = $3, next_run_at = $4,
			       finished_at = CASE WHEN $5 THEN NOW() ELSE NULL END,
			       result = COALESCE(result,'{}'::jsonb) || $6::jsonb, locked_by = '', updated_at = NOW()
			 WHERE id = $1`, t.Id, attempts, truncateErr(err.Error()), next, final, jsonOrEmpty(result)); e != nil {
			hlog.CtxWarnf(ctx, "task %d: mark failed: %v", t.Id, e)
		}
		hlog.CtxErrorf(ctx, "task %d (%s si=%d) attempt %d/%d failed: %v", t.Id, t.Verb, si.Id, attempts, t.MaxAttempts, err)
		switch t.Verb {
		case entity.TaskVerbProvision:
			setHostProvision(ctx, si.Id, entity.ProvisionStatusFailed, err.Error())
			if final {
				onProvisionFinalFailure(ctx, si, t, err.Error())
			}
		default:
			if t.Verb == entity.TaskVerbTerminate {
				markTerminateFailed(ctx, si.Id, err)
			}
			// 五个生命周期动作重试用尽都要有人知道（以前只有续费同步、变配会报）
			if final && lifecycleVerb(t.Verb) {
				alertFinalFailure(ctx, si, t, err)
			} else if attempts == 1 && lifecycleVerb(t.Verb) {
				// 排队异步做的任务（结清后解除暂停、后台改配置……）第一次失败：与当场失败同一口径，
				// 解除暂停、变配、续费同步马上告警。当场失败落的任务从第 1 次开始，走不到这里，不会重复报。
				alertInlineFailure(ctx, si, syncRequestOf(t), t.Id, err)
			}
		}
	}
}

// resetPollingWindowSQL 手动重试时用的 result 表达式：还在轮询阶段的任务重新给一个 30 分钟的轮询窗口
// （改 polling_since，不动 phase / external_id——重试照样只查进度，不重新开通）；其他任务原样。
const resetPollingWindowSQL = `CASE WHEN result->>'phase' = 'polling'
		            THEN result || jsonb_build_object('polling_since', NOW())
		            ELSE result END`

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

func finishTask(ctx context.Context, t *entity.ProvisionTask, status string, result map[string]any, errMsg string) {
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks
		   SET status = $2::text, attempts = attempts + CASE WHEN $2::text = 'succeeded' THEN 1 ELSE 0 END,
		       result = COALESCE(result,'{}'::jsonb) || $3::jsonb, last_error = $4,
		       finished_at = NOW(), locked_by = '', updated_at = NOW()
		 WHERE id = $1`, t.Id, status, jsonOrEmpty(result), truncateErr(errMsg)); err != nil {
		hlog.CtxWarnf(ctx, "task %d: finish(%s): %v", t.Id, status, err)
	}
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
func runProvisionTask(ctx context.Context, si *entity.ServiceInstance, t *entity.ProvisionTask) (map[string]any, bool, error) {
	// polling 阶段：上一轮已把渠道资源建出来（result.phase=polling），这轮只查进度
	if prev := anyToMap(t.Result); prev["phase"] == "polling" {
		if ext, _ := prev["external_id"].(string); ext != "" {
			return pollProvision(ctx, si, t, ext)
		}
	}
	setHostProvision(ctx, si.Id, entity.ProvisionStatusProvisioning, "")
	res, ptype, endpointID, skipped, err := provisionRemote(ctx, si, t.OrderId)
	if err != nil {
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
	result := map[string]any{
		"external_id": res.ExternalID,
		"status":      res.Status,
		"access":      protectAccessInfo(ctx, plugin.NormalizeAccess(res.AccessInfo)),
	}
	RecordUpstreamExpiry(ctx, si.Id, res.UpstreamExpiry, entity.UpstreamExpiryFromProvision)
	pp, _ := globals.ProvisionerPluginForEndpoint(ctx, ptype, endpointID)
	_, canPoll := pp.(plugin.ProvisionPoller)
	if res.Status == "provisioning" && canPoll {
		writeHostFromProvision(ctx, si, ptype, endpointID, res, entity.ProvisionStatusProvisioning)
		result["phase"] = "polling"
		result["polling_since"] = time.Now().Format(time.RFC3339Nano)
		return result, true, nil
	}
	writeHostFromProvision(ctx, si, ptype, endpointID, res, entity.ProvisionStatusActive)
	activateInstance(ctx, si, t.OrderId, "purchase")
	// 尽力补一次主机信息（PVE 开通时没有 IP）
	if d, ok := pp.(plugin.InstanceDescriber); ok {
		if info, e := d.Describe(ctx, plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: res.ExternalID}); e == nil && info != nil {
			applyInfoToHost(ctx, si.Id, info)
			RecordUpstreamExpiry(ctx, si.Id, info.UpstreamExpiry, entity.UpstreamExpiryFromProvision)
		}
	}
	return result, false, nil
}

// pollProvision 异步开通的进度查询。
func pollProvision(ctx context.Context, si *entity.ServiceInstance, t *entity.ProvisionTask, externalID string) (map[string]any, bool, error) {
	name, _, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return nil, false, errors.New("poll: provisioner unresolved")
	}
	// 渠道用不了时返回带「开通渠道不可用：」前缀的原因（与开通、生命周期同步同一句式）：
	// 以前这里是 "poll: provisioner disabled"，渠道恢复后自动重排认不出它，只能手动重试（复查「以后再说」第 3 条）
	pp, perr := globals.ProvisionerForEndpoint(ctx, name, endpointID)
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
	setHostProvision(ctx, si.Id, entity.ProvisionStatusActive, "")
	if info != nil {
		applyInfoToHost(ctx, si.Id, info)
		RecordUpstreamExpiry(ctx, si.Id, info.UpstreamExpiry, entity.UpstreamExpiryFromProvision)
	}
	activateInstance(ctx, si, t.OrderId, "purchase")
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
	pp, enabled := globals.ProvisionerPluginForEndpoint(ctx, name, endpointID)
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
