package domain_service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 上游任务运行器：每条 domain_tasks 是一次提交。
//
//	queued  ──提交──▶ polling ──轮询──▶ success
//	   │                 │
//	   │                 ├──▶ failed（订单行退款）
//	   └──────────────── └──▶ suspended（上游余额不足 / 长时间无结果；通知管理员，后台重试或取消退款）
//
// 临时错误（网络、上游限流、插件没启用）退避重试，不判失败；重试满 maxAttempts 才判失败。
// 多副本安全：认领用 FOR UPDATE SKIP LOCKED，同一条任务同一时刻只有一个进程在跑。

const (
	claimBatch      = 20
	maxAttempts     = 8
	pollTimeout     = 72 * time.Hour // 轮询这么久还没结果就挂起交人工
	staleRunning    = 5 * time.Minute
	taskExecTimeout = 90 * time.Second
)

// refundHook 退款入口（测试可替换）。
var refundHook = payment_service.RefundOrderPartToBalance

// nowFn 时间来源（测试可替换）。
var nowFn = time.Now

var workerID = func() string {
	h, _ := os.Hostname()
	return fmt.Sprintf("%s-%d", h, os.Getpid())
}()

// RunDueTasks 认领并执行一批到期任务，返回处理条数。
func RunDueTasks(ctx context.Context) int {
	if !dbReady() {
		return 0
	}
	// 进程中途死掉留下的 running：放回队列（有上游任务号的回到轮询）
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks
		SET status = CASE WHEN upstream_task_id <> '' THEN 'polling' ELSE 'queued' END, updated_at = NOW()
		WHERE status = 'running' AND locked_at < NOW() - make_interval(secs => $1)`, int(staleRunning.Seconds()))
	total := 0
	for round := 0; round < 5; round++ {
		rows, err := globals.DB.Pool.Query(ctx, `
			WITH due AS (
			    SELECT id FROM domain_tasks
			     WHERE status IN ('queued','polling') AND (next_run_at IS NULL OR next_run_at <= NOW())
			     ORDER BY next_run_at NULLS FIRST, id
			     LIMIT $1 FOR UPDATE SKIP LOCKED)
			UPDATE domain_tasks t SET status = 'running', locked_at = NOW(), updated_at = NOW()
			  FROM due WHERE t.id = due.id
			RETURNING t.*`, claimBatch)
		if err != nil {
			hlog.CtxErrorf(ctx, "domain tasks: claim: %v", err)
			return total
		}
		list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainTask])
		if err != nil {
			hlog.CtxErrorf(ctx, "domain tasks: scan: %v", err)
			return total
		}
		if len(list) == 0 {
			return total
		}
		for i := range list {
			executeTask(ctx, &list[i])
		}
		total += len(list)
		if len(list) < claimBatch {
			return total
		}
	}
	return total
}

func loadTask(ctx context.Context, id int64) (*entity.DomainTask, bool) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_tasks WHERE id = $1`, id)
	if err != nil {
		return nil, false
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainTask])
	if err != nil || len(list) == 0 {
		return nil, false
	}
	return &list[0], true
}

// backoff 第 n 次重试的等待：30s、1m、2m、4m … 封顶 30 分钟。
func backoff(n int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < n && d < 30*time.Minute; i++ {
		d *= 2
	}
	if d > 30*time.Minute {
		d = 30 * time.Minute
	}
	return d
}

// pollDelay 轮询间隔：刚提交的勤一点，越往后越慢。
func pollDelay(sinceSubmit time.Duration) time.Duration {
	switch {
	case sinceSubmit < 5*time.Minute:
		return 20 * time.Second
	case sinceSubmit < time.Hour:
		return 2 * time.Minute
	case sinceSubmit < 24*time.Hour:
		return 10 * time.Minute
	}
	return 30 * time.Minute
}

func executeTask(parent context.Context, t *entity.DomainTask) {
	ctx, cancel := context.WithTimeout(bg(parent), taskExecTimeout)
	defer cancel()
	// 收费注册商授权不可用时只挡还没提交上游的新注册、转入；续费、赎回、改 DNS、过户，
	// 以及已经提交上游在等结果的，照常办（复查 smart-2）
	isNew := t.UpstreamTaskId == "" && (t.Action == entity.DomainActionRegister || t.Action == entity.DomainActionTransfer)
	r, ok := registrarFor(ctx, t.Registrar, !isNew)
	if !ok {
		// 插件被停用 / 授权不可用 / 外部插件离线：不判失败，等恢复（授权恢复后自动接着办）
		retryLater(ctx, t, "注册商插件"+registrarOffReason(t.Registrar)+"："+t.Registrar, true)
		return
	}
	var (
		h   *plugin.OpHandle
		err error
	)
	if t.UpstreamTaskId == "" {
		h, err = submitTask(ctx, r, t)
	} else {
		h, err = r.P.QueryTask(ctx, plugin.TaskQuery{TaskID: t.UpstreamTaskId, Op: t.Action, Name: t.Name})
	}
	if err != nil {
		code, temp := plugin.RegistrarErrorCode(err)
		switch {
		case code == plugin.RegErrInsufficientFunds:
			suspendTask(ctx, t, code, err.Error())
		case temp:
			retryLater(ctx, t, err.Error(), false)
		case t.UpstreamTaskId != "":
			// 已经提交过、轮询却报业务错：上游可能已经办成了，不能自动退款，交人工确认
			suspendTask(ctx, t, code, "轮询上游任务出错："+err.Error())
		default:
			failTask(ctx, t, code, err.Error())
		}
		return
	}
	applyHandle(ctx, t, h)
}

// submitTask 按动作提交上游。幂等键 = 任务号-第几次提交：同一次提交重复调用不会重复扣上游的钱，
// 管理员「重试」会换一个新键（submit_seq+1），否则上游会把失败的那次原样还回来。
func submitTask(ctx context.Context, r *Registrar, t *entity.DomainTask) (*plugin.OpHandle, error) {
	req := toMap(t.Request)
	key := fmt.Sprintf("%s-%d", t.TaskNo, t.SubmitSeq)
	years := intOf(req, "years")
	if years <= 0 {
		years = 1
	}
	var dom *entity.Domain
	if t.DomainId > 0 {
		dom, _ = loadDomain(ctx, 0, t.DomainId)
	}
	uni := t.Name
	if dom != nil && dom.UnicodeName != "" {
		uni = dom.UnicodeName
	}
	contactUpstream := func() (string, error) {
		cid := int64Of(req, "contact_id")
		up, st := approvedUpstream(ctx, t.TenantId, cid, t.Registrar)
		if up == "" {
			return "", plugin.NewRegistrarError(plugin.RegErrInvalidContact, "持有人模板在该注册商的实名状态为%s", contactStatusLabel(st))
		}
		return up, nil
	}
	switch t.Action {
	case entity.DomainActionRegister:
		cid, err := contactUpstream()
		if err != nil {
			return nil, err
		}
		var ns []string
		if strOf(req, "dns_mode") == "custom" {
			ns = toStrings(req["name_servers"])
		}
		return r.P.Register(ctx, plugin.RegisterRequest{Name: t.Name, Unicode: uni, Years: years, ContactID: cid,
			NameServers: ns, IdempotencyKey: key})
	case entity.DomainActionTransfer:
		tp, ok := r.P.(plugin.RegistrarTransfer)
		if !ok || !plugin.RegistrarSupports(ctx, r.P, "transfer") {
			return nil, plugin.ErrRegistrarUnsupported
		}
		cid, err := contactUpstream()
		if err != nil {
			return nil, err
		}
		return tp.TransferIn(ctx, plugin.TransferRequest{Name: t.Name, Unicode: uni, AuthCode: strOf(req, "auth_code"),
			ContactID: cid, Years: 1, IdempotencyKey: key})
	case entity.DomainActionRenew:
		var exp time.Time
		if dom != nil {
			exp = time.Time(dom.ExpiresAt)
		}
		return r.P.Renew(ctx, plugin.RenewRequest{Name: t.Name, Years: years, CurrentExpiry: exp, IdempotencyKey: key})
	case entity.DomainActionRedeem:
		rp, ok := r.P.(plugin.RegistrarRedeem)
		if !ok || !plugin.RegistrarSupports(ctx, r.P, "redeem") {
			return nil, plugin.ErrRegistrarUnsupported
		}
		return rp.Redeem(ctx, plugin.RedeemRequest{Name: t.Name, IdempotencyKey: key})
	case entity.DomainActionNameServers:
		var ns []string
		if strOf(req, "dns_mode") == "custom" {
			ns = toStrings(req["name_servers"])
		}
		return r.P.SetNameServers(ctx, plugin.NameServerRequest{Name: t.Name, NameServers: ns, IdempotencyKey: key})
	case entity.DomainActionChangeContact:
		cp, ok := r.P.(plugin.RegistrarOwnerChange)
		if !ok || !plugin.RegistrarSupports(ctx, r.P, "change_contact") {
			return nil, plugin.ErrRegistrarUnsupported
		}
		cid, err := contactUpstream()
		if err != nil {
			return nil, err
		}
		return cp.ChangeContact(ctx, plugin.ChangeContactRequest{Name: t.Name, ContactID: cid, IdempotencyKey: key})
	}
	return nil, plugin.NewRegistrarError(plugin.RegErrUnsupported, "未知动作 %s", t.Action)
}

// applyHandle 处理一次提交/轮询的结果。
func applyHandle(ctx context.Context, t *entity.DomainTask, h *plugin.OpHandle) {
	if h == nil {
		retryLater(ctx, t, "注册商返回为空", false)
		return
	}
	switch h.Status {
	case plugin.OpSuccess:
		succeedTask(ctx, t, h)
	case plugin.OpFailed:
		msg := h.Message
		if msg == "" {
			msg = "上游返回失败"
		}
		if h.FailCode == plugin.RegErrInsufficientFunds {
			suspendTask(ctx, t, h.FailCode, msg)
			return
		}
		fc := h.FailCode
		if fc == "" {
			fc = plugin.RegErrUpstream
		}
		failTask(ctx, t, fc, msg)
	default: // pending
		if h.TaskID == "" {
			retryLater(ctx, t, "注册商返回处理中但没有任务号", false)
			return
		}
		now := nowFn()
		submitted := time.Time(t.SubmittedAt)
		if t.UpstreamTaskId == "" || submitted.IsZero() {
			submitted = now
		}
		if now.Sub(submitted) > pollTimeout {
			suspendTask(ctx, t, "timeout", fmt.Sprintf("上游超过 %d 小时没有结果", int(pollTimeout.Hours())))
			return
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = 'polling', upstream_task_id = $2,
			submitted_at = COALESCE(submitted_at, NOW()), next_run_at = $3, last_error = '', updated_at = NOW()
			WHERE id = $1 AND status = 'running'`, t.Id, h.TaskID, now.Add(pollDelay(now.Sub(submitted))))
		if t.OrderItemId > 0 {
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'processing', updated_at = NOW()
				WHERE id = $1 AND status IN ('queued','suspended')`, t.OrderItemId)
		}
	}
}

// retryLater 临时错误：退避后再来。keepAttempts=true 时不计次数（插件没启用这类等人处理的情况）。
func retryLater(ctx context.Context, t *entity.DomainTask, msg string, keepAttempts bool) {
	attempts := t.Attempts
	if !keepAttempts {
		attempts++
	}
	if !keepAttempts && attempts >= maxAttempts {
		if t.UpstreamTaskId != "" {
			suspendTask(ctx, t, plugin.RegErrUpstream, "多次查询上游失败："+msg)
		} else {
			failTask(ctx, t, plugin.RegErrUpstream, "多次提交上游失败："+msg)
		}
		return
	}
	delay := backoff(attempts)
	if keepAttempts {
		delay = 10 * time.Minute
	}
	back := entity.DomainTaskQueued
	if t.UpstreamTaskId != "" {
		back = entity.DomainTaskPolling
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = $2, attempts = $3, last_error = $4, next_run_at = $5, updated_at = NOW()
		WHERE id = $1 AND status = 'running'`, t.Id, back, attempts, truncate(msg, 500), nowFn().Add(delay))
	hlog.CtxWarnf(ctx, "domain task %s(%s %s) 稍后重试(%d): %s", t.TaskNo, t.Action, t.Name, attempts, msg)
}

// suspendTask 挂起：不退款，通知管理员。订单行同步挂起。
func suspendTask(ctx context.Context, t *entity.DomainTask, failCode, msg string) {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = 'suspended', fail_code = $2, last_error = $3, updated_at = NOW()
		WHERE id = $1 AND status = 'running'`, t.Id, failCode, truncate(msg, 500))
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	if t.OrderItemId > 0 {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'suspended', fail_reason = $2, updated_at = NOW()
			WHERE id = $1 AND status IN ('queued','processing')`, t.OrderItemId, truncate(msg, 500))
		setFulfillment(ctx, t.OrderId)
	}
	reason := msg
	if failCode == plugin.RegErrInsufficientFunds {
		reason = "上游注册商账户余额不足（" + msg + "），请给上游充值后在后台「域名任务」里重试"
	}
	hlog.CtxWarnf(ctx, "[ALERT] domain task %s 挂起: %s %s: %s", t.TaskNo, t.Action, t.Name, reason)
	sendOps(ctx, EventTaskSuspended, "domain_task_suspended", map[string]string{
		"name": t.Name, "action": ActionLabel(t.Action), "reason": reason, "task_no": t.TaskNo,
	})
}

// failTask 失败：订单行退款；非订单操作（改 DNS、过户）只记失败并通知客户。
func failTask(ctx context.Context, t *entity.DomainTask, failCode, msg string) {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = 'failed', fail_code = $2, last_error = $3,
		finished_at = NOW(), updated_at = NOW() WHERE id = $1 AND status IN ('running','suspended')`, t.Id, failCode, truncate(msg, 500))
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	hlog.CtxWarnf(ctx, "domain task %s 失败: %s %s: [%s] %s", t.TaskNo, t.Action, t.Name, failCode, msg)
	if t.OrderItemId > 0 {
		failItem(ctx, t.OrderItemId, t.TaskNo, failReasonText(failCode, msg), true)
		return
	}
	sendTenant(ctx, t.TenantId, EventTaskFailed, "domain_task_failed", map[string]string{
		"name": t.Name, "action": ActionLabel(t.Action), "reason": failReasonText(failCode, msg), "refund": "无需退款",
	})
}

func failReasonText(failCode, msg string) string {
	switch failCode {
	case plugin.RegErrDomainTaken:
		return "域名已被注册（" + msg + "）"
	case plugin.RegErrInvalidAuthCode:
		return "转移码错误（" + msg + "）"
	case plugin.RegErrInvalidContact:
		return "持有人模板不可用（" + msg + "）"
	}
	return msg
}

// succeedTask 成功：把结果作用到域名上。
func succeedTask(ctx context.Context, t *entity.DomainTask, h *plugin.OpHandle) {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = 'success', upstream_task_id = COALESCE(NULLIF($2, ''), upstream_task_id),
		result = $3::jsonb, last_error = '', fail_code = '', submitted_at = COALESCE(submitted_at, NOW()), finished_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND status = 'running'`, t.Id, h.TaskID, jsonStr(h))
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	req := toMap(t.Request)
	years := intOf(req, "years")
	if years <= 0 {
		years = 1
	}
	now := nowFn()
	info := h.Domain
	dom, _ := loadDomain(ctx, 0, t.DomainId)
	switch t.Action {
	case entity.DomainActionRegister, entity.DomainActionTransfer:
		reg, exp := now, now.AddDate(years, 0, 0)
		if t.Action == entity.DomainActionTransfer {
			exp = now.AddDate(1, 0, 0)
		}
		var ns []string
		if info != nil {
			if !info.RegisteredAt.IsZero() {
				reg = info.RegisteredAt
			}
			if !info.ExpiresAt.IsZero() {
				exp = info.ExpiresAt
			}
			ns = info.NameServers
		}
		if len(ns) == 0 && strOf(req, "dns_mode") == "custom" {
			ns = toStrings(req["name_servers"])
		}
		locked := false
		if info != nil && info.Locked != nil {
			locked = *info.Locked
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET status = 'active', registered_at = $2, expires_at = $3,
			name_servers = CASE WHEN $4::jsonb = '[]'::jsonb THEN name_servers ELSE $4::jsonb END, locked = $5,
			upstream_status = $6, remind_stage = 0, last_synced_at = NOW(), updated_at = NOW() WHERE id = $1`,
			t.DomainId, reg, exp, jsonStr(nonNilStrings(ns)), locked, upstreamStatus(info))
		dropCheckCache(ctx, t.Name)
		ev, key := EventRegistered, "domain_registered"
		if t.Action == entity.DomainActionTransfer {
			ev, key = EventTransferred, "domain_transferred"
		}
		sendTenant(ctx, t.TenantId, ev, key, map[string]string{"name": domainLabel(dom, t.Name), "expires_at": dateOf(exp)})
	case entity.DomainActionRenew, entity.DomainActionRedeem:
		var exp time.Time
		if info != nil && !info.ExpiresAt.IsZero() {
			exp = info.ExpiresAt
		} else if dom != nil {
			base := time.Time(dom.ExpiresAt)
			if t.Action == entity.DomainActionRedeem || base.IsZero() {
				base = now
			}
			n := years
			if t.Action == entity.DomainActionRedeem {
				n = 1
			}
			exp = base.AddDate(n, 0, 0)
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET status = 'active', expires_at = COALESCE($2, expires_at),
			upstream_status = COALESCE(NULLIF($3, ''), upstream_status), remind_stage = 0, last_synced_at = NOW(), updated_at = NOW()
			WHERE id = $1`, t.DomainId, nullTime(exp), upstreamStatus(info))
		sendTenant(ctx, t.TenantId, EventRenewed, "domain_renewed", map[string]string{"name": domainLabel(dom, t.Name), "expires_at": dateOf(exp)})
	case entity.DomainActionNameServers:
		ns := toStrings(req["name_servers"])
		mode := nonEmpty(strOf(req, "dns_mode"), "default")
		if mode == "default" {
			ns = []string{}
			if info != nil && len(info.NameServers) > 0 {
				ns = info.NameServers
			} else if r, ok := registrarForExisting(ctx, t.Registrar); ok {
				ns = nonNilStrings(r.Info.DefaultNameServers)
			}
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET dns_mode = $2, name_servers = $3::jsonb, updated_at = NOW() WHERE id = $1`,
			t.DomainId, mode, jsonStr(nonNilStrings(ns)))
	case entity.DomainActionChangeContact:
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET contact_id = $2, updated_at = NOW() WHERE id = $1`,
			t.DomainId, int64Of(req, "contact_id"))
	}
	if t.OrderItemId > 0 {
		// 转移码用完就清掉，不在库里留着
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'success', settings = settings - 'auth_code',
			fail_reason = '', updated_at = NOW() WHERE id = $1`, t.OrderItemId)
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET request = request - 'auth_code' WHERE id = $1`, t.Id)
		setFulfillment(ctx, t.OrderId)
	}
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func upstreamStatus(info *plugin.DomainInfo) string {
	if info == nil {
		return ""
	}
	return truncate(info.Status, 60)
}

func domainLabel(d *entity.Domain, fallback string) string {
	if d != nil && d.UnicodeName != "" {
		return d.UnicodeName
	}
	return fallback
}

// RetryTask 管理员重试一条挂起（或失败的非订单）任务。
// 上游余额不足：换新幂等键重新提交；长时间无结果：保留上游任务号继续轮询。
func RetryTask(ctx context.Context, id, adminID int64) *Err {
	t, ok := loadTask(ctx, id)
	if !ok {
		return fail(code.DomainTaskNotFound)
	}
	retryable := t.Status == entity.DomainTaskSuspended || (t.Status == entity.DomainTaskFailed && t.OrderItemId == 0)
	if !retryable {
		return fail(code.DomainTaskNotRetryable)
	}
	repoll := t.Status == entity.DomainTaskSuspended && t.UpstreamTaskId != "" && t.FailCode != plugin.RegErrInsufficientFunds
	var err error
	if repoll {
		_, err = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = 'polling', attempts = 0, next_run_at = NOW(),
			submitted_at = NOW(), last_error = '', fail_code = '', actor_type = 'admin', actor_id = $2, updated_at = NOW()
			WHERE id = $1 AND status = 'suspended'`, id, adminID)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = 'queued', upstream_task_id = '', submit_seq = submit_seq + 1,
			attempts = 0, next_run_at = NOW(), submitted_at = NULL, finished_at = NULL, last_error = '', fail_code = '',
			actor_type = 'admin', actor_id = $2, updated_at = NOW()
			WHERE id = $1 AND status IN ('suspended','failed')`, id, adminID)
	}
	if err != nil {
		return failf(code.DomainSaveFailed, "%v", err)
	}
	if t.OrderItemId > 0 {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'processing', fail_reason = '', updated_at = NOW()
			WHERE id = $1 AND status = 'suspended'`, t.OrderItemId)
		setFulfillment(ctx, t.OrderId)
	}
	hlog.CtxInfof(ctx, "domain task %s 管理员 %d 重试（repoll=%v）", t.TaskNo, adminID, repoll)
	KickTasks(ctx)
	return nil
}

// CancelTask 管理员放弃一条挂起的任务：订单行判失败并退款（上游确认没办成时用）。
func CancelTask(ctx context.Context, id, adminID int64, reason string) *Err {
	t, ok := loadTask(ctx, id)
	if !ok {
		return fail(code.DomainTaskNotFound)
	}
	if t.Status != entity.DomainTaskSuspended {
		return fail(code.DomainTaskNotRetryable)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "管理员取消"
	}
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET status = 'cancelled', last_error = $2, actor_type = 'admin',
		actor_id = $3, finished_at = NOW(), updated_at = NOW() WHERE id = $1 AND status = 'suspended'`, id, truncate(reason, 500), adminID)
	if err != nil || tag.RowsAffected() == 0 {
		return fail(code.DomainTaskNotRetryable)
	}
	if t.OrderItemId > 0 {
		failItem(ctx, t.OrderItemId, t.TaskNo, reason, true)
	}
	return nil
}

// TaskFilter 任务列表筛选。
type TaskFilter struct {
	TenantID int64
	DomainID int64
	Status   string
	Action   string
	Keyword  string
	Page     int
	Limit    int
}

// TaskView 任务（操作记录）。
type TaskView struct {
	entity.DomainTask
	ActionLabel string `json:"action_label"`
	OrderNo     string `json:"order_no,omitempty"`
	TenantName  string `json:"tenant_name,omitempty"`
	// Retryable / Cancellable 管理端按钮
	Retryable   bool `json:"retryable"`
	Cancellable bool `json:"cancellable"`
}

// ListTasks 任务列表（客户端「操作记录」/ 管理端「上游任务」）。tenantID=0 管理端。
func ListTasks(ctx context.Context, f TaskFilter) ([]TaskView, int64) {
	page, limit := clampPage(f.Page, f.Limit)
	where := []string{"1=1"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + itoa(len(args)) }
	if f.TenantID > 0 {
		where = append(where, "t.tenant_id = "+arg(f.TenantID))
	}
	if f.DomainID > 0 {
		where = append(where, "t.domain_id = "+arg(f.DomainID))
	}
	if f.Status != "" {
		where = append(where, "t.status = "+arg(f.Status))
	}
	if f.Action != "" {
		where = append(where, "t.action = "+arg(f.Action))
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		p := arg("%" + strings.ToLower(kw) + "%")
		where = append(where, "(t.name ILIKE "+p+" OR t.task_no ILIKE "+p+" OR t.upstream_task_id ILIKE "+p+")")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_tasks t WHERE `+cond, args...).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT t.* FROM domain_tasks t WHERE `+cond+
		` ORDER BY t.id DESC LIMIT `+itoa(limit)+` OFFSET `+itoa((page-1)*limit), args...)
	if err != nil {
		return []TaskView{}, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainTask])
	if err != nil {
		return []TaskView{}, total
	}
	oids, tids := []int64{}, []int64{}
	for _, t := range list {
		if t.OrderId > 0 {
			oids = append(oids, t.OrderId)
		}
		tids = append(tids, t.TenantId)
	}
	nos := map[int64]string{}
	if len(oids) > 0 {
		if r2, err := globals.DB.Pool.Query(ctx, `SELECT id, order_no FROM orders WHERE id = ANY($1)`, oids); err == nil {
			for r2.Next() {
				var id int64
				var no string
				if r2.Scan(&id, &no) == nil {
					nos[id] = no
				}
			}
			r2.Close()
		}
	}
	var names map[int64]string
	if f.TenantID == 0 {
		names = tenantNames(ctx, tids)
	}
	out := make([]TaskView, 0, len(list))
	for _, t := range list {
		v := TaskView{DomainTask: t, ActionLabel: ActionLabel(t.Action), OrderNo: nos[t.OrderId]}
		if f.TenantID == 0 {
			v.TenantName = names[t.TenantId]
			v.Retryable = t.Status == entity.DomainTaskSuspended || (t.Status == entity.DomainTaskFailed && t.OrderItemId == 0)
			v.Cancellable = t.Status == entity.DomainTaskSuspended
		}
		out = append(out, v)
	}
	return out, total
}
