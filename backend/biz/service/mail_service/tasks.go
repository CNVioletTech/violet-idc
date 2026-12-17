package mail_service

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/upstreamtask"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 上游任务运行器：每条 mail_tasks 是一次提交（与域名同一套状态机，公共部分在 pkg/upstreamtask）。
//
//	queued  ──提交──▶ polling ──轮询──▶ success
//	   │                 │
//	   │                 ├──▶ failed（订单行退款；开通时域名不能用 → 邮箱退回待绑定域名，不退款）
//	   └──────────────── └──▶ suspended（上游余额不足 / 长时间无结果；通知管理员，后台重试或取消退款）
//
// 临时错误（网络、上游限流、插件没启用）退避重试，不判失败；重试满 MaxAttempts 才判失败。

const taskTable = "mail_tasks"

// RunDueTasks 认领并执行一批到期任务，返回处理条数。
func RunDueTasks(ctx context.Context) int {
	if !dbReady() {
		return 0
	}
	upstreamtask.RecoverStale(ctx, globals.DB.Pool, taskTable)
	total := 0
	for round := 0; round < 5; round++ {
		list, err := upstreamtask.Claim[entity.MailTask](ctx, globals.DB.Pool, taskTable, upstreamtask.ClaimBatch)
		if err != nil {
			hlog.CtxErrorf(ctx, "mail tasks: claim: %v", err)
			return total
		}
		if len(list) == 0 {
			return total
		}
		for i := range list {
			executeTask(ctx, &list[i])
		}
		total += len(list)
		if len(list) < upstreamtask.ClaimBatch {
			return total
		}
	}
	return total
}

func loadTask(ctx context.Context, id int64) (*entity.MailTask, bool) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM mail_tasks WHERE id = $1`, id)
	if err != nil {
		return nil, false
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.MailTask])
	if err != nil || len(list) == 0 {
		return nil, false
	}
	return &list[0], true
}

func executeTask(parent context.Context, t *entity.MailTask) {
	ctx, cancel := context.WithTimeout(bg(parent), upstreamtask.ExecTimeout)
	defer cancel()
	// 收费服务商授权不可用时只挡还没提交上游的新开通；续费、加用户、升级、换绑，以及已经提交上游在等结果的，
	// 照常办（复查 smart-2）
	isNew := t.Action == entity.MailActionCreate && t.UpstreamTaskId == ""
	p, ok := providerFor(ctx, t.Provider, !isNew)
	if !ok {
		// 插件被停用 / 授权不可用 / 外部插件离线：不判失败，等恢复（授权恢复后自动接着办）
		retryLater(ctx, t, "邮箱服务商插件"+providerOffReason(t.Provider)+"："+t.Provider, true, 10*time.Minute)
		return
	}
	// 同一张单里一起买的域名还在注册：等它生效再开通邮箱（不计重试次数）
	if t.Action == entity.MailActionCreate && t.UpstreamTaskId == "" {
		if ref, found := lookupDomain(ctx, t.TenantId, t.Domain); found && ref.Pending {
			retryLater(ctx, t, "等域名 "+t.Domain+" 注册完成", true, 2*time.Minute)
			return
		}
	}
	var (
		h   *plugin.MailOpHandle
		err error
	)
	mb, _ := loadMailbox(ctx, 0, t.MailboxId)
	if t.UpstreamTaskId == "" {
		h, err = submitTask(ctx, p, t, mb)
	} else {
		h, err = p.P.QueryTask(ctx, plugin.MailTaskQuery{TaskID: t.UpstreamTaskId, Op: t.Action, MailRef: refOf(mb, t.Domain)})
	}
	if err != nil {
		fc, temp := plugin.MailErrorCode(err)
		switch {
		case fc == plugin.MailErrInsufficientFunds:
			suspendTask(ctx, t, fc, err.Error())
		case temp:
			retryLater(ctx, t, err.Error(), false, 0)
		case t.UpstreamTaskId != "":
			// 已经提交过、轮询却报业务错：上游可能已经办成了，不能自动退款，交人工确认
			suspendTask(ctx, t, fc, "轮询上游任务出错："+err.Error())
		default:
			failTask(ctx, t, fc, err.Error())
		}
		return
	}
	applyHandle(ctx, t, h)
}

func refOf(mb *entity.MailMailbox, domain string) plugin.MailRef {
	if mb == nil {
		return plugin.MailRef{Domain: domain}
	}
	return plugin.MailRef{UpstreamID: mb.UpstreamId, Domain: nonEmpty(mb.Domain, domain)}
}

// randomPassword 开通时的管理员初始密码：16 位，含大小写字母和数字。平台不保存，
// 客户在控制台用「重置管理员密码」改成自己的。
func randomPassword() string {
	const (
		lower = "abcdefghijkmnpqrstuvwxyz"
		upper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		digit = "23456789"
	)
	all := lower + upper + digit
	pick := func(set string) byte {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return set[time.Now().UnixNano()%int64(len(set))]
		}
		return set[n.Int64()]
	}
	b := []byte{pick(upper), pick(lower), pick(digit)}
	for len(b) < 16 {
		b = append(b, pick(all))
	}
	// 打乱前三位的位置
	for i := len(b) - 1; i > 0; i-- {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		j := int(n.Int64())
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

// submitTask 按动作提交上游。幂等键 = 任务号-第几次提交（同 docs/mail-provider-plugin.md §1.3）。
func submitTask(ctx context.Context, p *Provider, t *entity.MailTask, mb *entity.MailMailbox) (*plugin.MailOpHandle, error) {
	req := toMap(t.Request)
	key := fmt.Sprintf("%s-%d", t.TaskNo, t.SubmitSeq)
	if mb == nil {
		return nil, plugin.NewMailError(plugin.MailErrUpstream, "邮箱记录不存在")
	}
	ref := refOf(mb, t.Domain)
	switch t.Action {
	case entity.MailActionCreate:
		years := intOf(req, "years")
		if years <= 0 {
			years = 1
		}
		return p.P.Create(ctx, plugin.MailCreateRequest{Domain: t.Domain, Edition: mb.Edition, Users: mb.Users, Years: years,
			AdminPassword: randomPassword(), IdempotencyKey: key})
	case entity.MailActionRenew:
		years := intOf(req, "years")
		if years <= 0 {
			years = 1
		}
		return p.P.Renew(ctx, plugin.MailRenewRequest{MailRef: ref, Edition: mb.Edition, Users: mb.Users, Years: years,
			CurrentExpiry: time.Time(mb.ExpiresAt), IdempotencyKey: key})
	case entity.MailActionAddUsers:
		add := intOf(req, "add_users")
		if add <= 0 {
			return nil, plugin.NewMailError(plugin.MailErrInvalidRequest, "增加的用户数不正确")
		}
		return p.P.SetUsers(ctx, plugin.MailUsersRequest{MailRef: ref, Edition: mb.Edition, Users: mb.Users + add, IdempotencyKey: key})
	case entity.MailActionUpgrade:
		up, ok := p.P.(plugin.MailEditionUpgrader)
		if !ok || !plugin.MailSupports(ctx, p.P, "upgrade_edition") {
			return nil, plugin.ErrMailUnsupported
		}
		target, ok := editionByID(ctx, int64Of(req, "target_edition_id"))
		if !ok {
			return nil, plugin.NewMailError(plugin.MailErrInvalidRequest, "要升级到的版本已不存在")
		}
		return up.UpgradeEdition(ctx, plugin.MailUpgradeRequest{MailRef: ref, FromEdition: mb.Edition, ToEdition: target.Edition,
			Users: mb.Users, IdempotencyKey: key})
	case entity.MailActionChangeDomain:
		ch, ok := p.P.(plugin.MailDomainChanger)
		if !ok || !plugin.MailSupports(ctx, p.P, "change_domain") {
			return nil, plugin.ErrMailUnsupported
		}
		return ch.ChangeDomain(ctx, plugin.MailChangeDomainRequest{MailRef: ref, NewDomain: t.Domain, IdempotencyKey: key})
	}
	return nil, plugin.NewMailError(plugin.MailErrUnsupported, "未知动作 %s", t.Action)
}

// applyHandle 处理一次提交 / 轮询的结果。
func applyHandle(ctx context.Context, t *entity.MailTask, h *plugin.MailOpHandle) {
	if h == nil {
		retryLater(ctx, t, "邮箱服务商返回为空", false, 0)
		return
	}
	switch h.Status {
	case plugin.OpSuccess:
		succeedTask(ctx, t, h)
	case plugin.OpFailed:
		msg := nonEmpty(h.Message, "上游返回失败")
		if h.FailCode == plugin.MailErrInsufficientFunds {
			suspendTask(ctx, t, h.FailCode, msg)
			return
		}
		failTask(ctx, t, nonEmpty(h.FailCode, plugin.MailErrUpstream), msg)
	default: // pending
		if h.TaskID == "" {
			retryLater(ctx, t, "邮箱服务商返回处理中但没有任务号", false, 0)
			return
		}
		now := nowFn()
		submitted := time.Time(t.SubmittedAt)
		if t.UpstreamTaskId == "" || submitted.IsZero() {
			submitted = now
		}
		if now.Sub(submitted) > upstreamtask.PollTimeout {
			suspendTask(ctx, t, "timeout", fmt.Sprintf("上游超过 %d 小时没有结果", int(upstreamtask.PollTimeout.Hours())))
			return
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = 'polling', upstream_task_id = $2,
			submitted_at = COALESCE(submitted_at, NOW()), next_run_at = $3, last_error = '', updated_at = NOW()
			WHERE id = $1 AND status = 'running'`, t.Id, h.TaskID, now.Add(upstreamtask.PollDelay(now.Sub(submitted))))
		if t.OrderItemId > 0 {
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'processing', updated_at = NOW()
				WHERE id = $1 AND status IN ('queued','suspended')`, t.OrderItemId)
		}
	}
}

// retryLater 临时错误：退避后再来。keepAttempts=true 时不计次数（等插件恢复、等域名注册这类等人 / 等别的事的情况）。
func retryLater(ctx context.Context, t *entity.MailTask, msg string, keepAttempts bool, delay time.Duration) {
	attempts := t.Attempts
	if !keepAttempts {
		attempts++
		if attempts >= upstreamtask.MaxAttempts {
			if t.UpstreamTaskId != "" {
				suspendTask(ctx, t, plugin.MailErrUpstream, "多次查询上游失败："+msg)
			} else {
				failTask(ctx, t, plugin.MailErrUpstream, "多次提交上游失败："+msg)
			}
			return
		}
		delay = upstreamtask.Backoff(attempts)
	}
	back := entity.MailTaskQueued
	if t.UpstreamTaskId != "" {
		back = entity.MailTaskPolling
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = $2, attempts = $3, last_error = $4, next_run_at = $5, updated_at = NOW()
		WHERE id = $1 AND status = 'running'`, t.Id, back, attempts, truncate(msg, 500), nowFn().Add(delay))
	hlog.CtxWarnf(ctx, "mail task %s(%s %s) 稍后重试(%d): %s", t.TaskNo, t.Action, t.Domain, attempts, msg)
}

// suspendTask 挂起：不退款，通知管理员。订单行同步挂起。
func suspendTask(ctx context.Context, t *entity.MailTask, failCode, msg string) {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = 'suspended', fail_code = $2, last_error = $3, updated_at = NOW()
		WHERE id = $1 AND status = 'running'`, t.Id, failCode, truncate(msg, 500))
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	if t.OrderItemId > 0 {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'suspended', fail_reason = $2, updated_at = NOW()
			WHERE id = $1 AND status IN ('queued','processing')`, t.OrderItemId, truncate(msg, 500))
		setFulfillment(ctx, t.OrderId)
	}
	reason := msg
	if failCode == plugin.MailErrInsufficientFunds {
		reason = "上游邮箱服务商账户余额不足（" + msg + "），请给上游充值后在后台「企业邮箱 › 上游任务」里重试"
	}
	hlog.CtxWarnf(ctx, "[ALERT] mail task %s 挂起: %s %s: %s", t.TaskNo, t.Action, t.Domain, reason)
	sendOps(ctx, EventTaskSuspended, "mail_task_suspended", map[string]string{
		"domain": domainOrPending(t.Domain), "action": ActionLabel(t.Action), "reason": reason, "task_no": t.TaskNo,
	})
}

// failTask 失败。开通时「域名不能用」不退款、邮箱退回待绑定；其余订单行退款；换绑域名只记失败并通知。
func failTask(ctx context.Context, t *entity.MailTask, failCode, msg string) {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = 'failed', fail_code = $2, last_error = $3,
		finished_at = NOW(), updated_at = NOW() WHERE id = $1 AND status IN ('running','suspended')`, t.Id, failCode, truncate(msg, 500))
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	hlog.CtxWarnf(ctx, "mail task %s 失败: %s %s: [%s] %s", t.TaskNo, t.Action, t.Domain, failCode, msg)
	if t.Action == entity.MailActionCreate && failCode == plugin.MailErrDomainUnavailable && t.OrderItemId > 0 {
		revertToPendingDomain(ctx, t, msg)
		return
	}
	if t.OrderItemId > 0 {
		failItem(ctx, t.OrderItemId, failReasonText(failCode, msg), true)
		return
	}
	sendTenant(ctx, t.TenantId, EventTaskFailed, "mail_task_failed", map[string]string{
		"domain": domainOrPending(t.Domain), "action": ActionLabel(t.Action), "reason": failReasonText(failCode, msg), "refund": "无需退款",
	})
}

// revertToPendingDomain 开通时上游说域名不能用：邮箱退回「待绑定域名」，订单行回到 awaiting_domain，钱不退（换个域名再开）。
func revertToPendingDomain(ctx context.Context, t *entity.MailTask, msg string) {
	reason := fmt.Sprintf("域名 %s 不能开通企业邮箱：%s", t.Domain, msg)
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET status = 'pending_domain', domain = '', unicode_domain = '', live = false,
		fail_reason = $2, updated_at = NOW() WHERE id = $1 AND status = 'opening'`, t.MailboxId, truncate(reason, 500))
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'awaiting_domain', domain = '', fail_reason = $2, updated_at = NOW()
		WHERE id = $1 AND status IN ('queued','processing','suspended')`, t.OrderItemId, truncate(reason, 500))
	setFulfillment(ctx, t.OrderId)
	sendTenant(ctx, t.TenantId, EventDomainRejected, "mail_domain_rejected", map[string]string{"domain": t.Domain, "reason": msg})
}

func failReasonText(failCode, msg string) string {
	switch failCode {
	case plugin.MailErrDomainUnavailable:
		return "域名不能使用（" + msg + "）"
	case plugin.MailErrInvalidRequest:
		return "服务商不接受这次的配置（" + msg + "）"
	}
	return msg
}

// succeedTask 成功：把结果作用到邮箱上。
func succeedTask(ctx context.Context, t *entity.MailTask, h *plugin.MailOpHandle) {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = 'success', upstream_task_id = COALESCE(NULLIF($2, ''), upstream_task_id),
		result = $3::jsonb, last_error = '', fail_code = '', submitted_at = COALESCE(submitted_at, NOW()), finished_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND status = 'running'`, t.Id, h.TaskID, jsonStr(h))
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	req := toMap(t.Request)
	now := nowFn()
	info := h.Mailbox
	mb, _ := loadMailbox(ctx, 0, t.MailboxId)
	if mb == nil {
		hlog.CtxErrorf(ctx, "[ALERT] mail task %s 成功但邮箱 %d 不存在", t.TaskNo, t.MailboxId)
		return
	}
	years := intOf(req, "years")
	if years <= 0 {
		years = 1
	}
	var exp time.Time
	if info != nil && !info.ExpiresAt.IsZero() {
		exp = info.ExpiresAt
	}
	switch t.Action {
	case entity.MailActionCreate:
		opened := now
		if info != nil && !info.CreatedAt.IsZero() {
			opened = info.CreatedAt
		}
		if exp.IsZero() {
			exp = now.AddDate(years, 0, 0)
		}
		users := mb.Users
		var upID, webmail, admin, upStatus string
		if info != nil {
			upID, webmail, admin, upStatus = info.UpstreamID, info.WebmailURL, info.AdminAccount, info.Status
			if info.Users > 0 {
				users = info.Users
			}
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET status = 'active', opened_at = $2, expires_at = $3,
			upstream_id = COALESCE(NULLIF($4, ''), upstream_id), webmail_url = COALESCE(NULLIF($5, ''), webmail_url),
			admin_account = COALESCE(NULLIF($6, ''), admin_account), upstream_status = $7, users = $8, fail_reason = '',
			remind_stage = 0, last_synced_at = NOW(), updated_at = NOW() WHERE id = $1`,
			mb.Id, opened, exp, upID, webmail, admin, truncate(upStatus, 60), users)
		sendTenant(ctx, t.TenantId, EventOpened, "mail_opened", map[string]string{"domain": nonEmpty(mb.UnicodeDomain, t.Domain),
			"edition": mb.EditionTitle, "users": itoa(users), "expires_at": dateOf(exp)})
	case entity.MailActionRenew:
		if exp.IsZero() {
			base := time.Time(mb.ExpiresAt)
			if base.IsZero() {
				base = now
			}
			exp = base.AddDate(years, 0, 0)
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET status = 'active', expires_at = $2, remind_stage = 0,
			last_synced_at = NOW(), updated_at = NOW() WHERE id = $1`, mb.Id, exp)
		sendTenant(ctx, t.TenantId, EventRenewed, "mail_renewed", map[string]string{"domain": nonEmpty(mb.UnicodeDomain, mb.Domain), "expires_at": dateOf(exp)})
	case entity.MailActionAddUsers:
		users := mb.Users + intOf(req, "add_users")
		if info != nil && info.Users > 0 {
			users = info.Users
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET users = $2, expires_at = COALESCE($3, expires_at), updated_at = NOW() WHERE id = $1`,
			mb.Id, users, nullTime(exp))
		sendTenant(ctx, t.TenantId, EventUpdated, "mail_updated", map[string]string{"domain": nonEmpty(mb.UnicodeDomain, mb.Domain),
			"action": ActionLabel(t.Action), "detail": "用户数增加到 " + itoa(users) + " 个"})
	case entity.MailActionUpgrade:
		target, ok := editionByID(ctx, int64Of(req, "target_edition_id"))
		if !ok {
			hlog.CtxErrorf(ctx, "[ALERT] mail task %s 升级成功但目标版本已删除", t.TaskNo)
			break
		}
		p, _ := providerForExisting(ctx, target.Provider)
		title := editionTitle(target, p)
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET edition_id = $2, edition = $3, edition_title = $4,
			expires_at = COALESCE($5, expires_at), updated_at = NOW() WHERE id = $1`, mb.Id, target.Id, target.Edition, title, nullTime(exp))
		sendTenant(ctx, t.TenantId, EventUpdated, "mail_updated", map[string]string{"domain": nonEmpty(mb.UnicodeDomain, mb.Domain),
			"action": ActionLabel(t.Action), "detail": "已升级为" + title})
	case entity.MailActionChangeDomain:
		uni := strOf(req, "unicode_domain")
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET domain = $2, unicode_domain = $3, live = true,
			webmail_url = '', updated_at = NOW() WHERE id = $1`, mb.Id, t.Domain, nonEmpty(uni, t.Domain)); err != nil {
			hlog.CtxErrorf(ctx, "[ALERT] mail task %s 换绑成功但本地改域名失败: %v", t.TaskNo, err)
		}
		if info != nil && info.WebmailURL != "" {
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET webmail_url = $2 WHERE id = $1`, mb.Id, info.WebmailURL)
		}
		sendTenant(ctx, t.TenantId, EventUpdated, "mail_updated", map[string]string{"domain": nonEmpty(uni, t.Domain),
			"action": ActionLabel(t.Action), "detail": "邮箱域名已换成 " + nonEmpty(uni, t.Domain) + "，请按控制台提示添加新域名的解析记录"})
	}
	if t.OrderItemId > 0 {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'success', fail_reason = '', updated_at = NOW() WHERE id = $1`, t.OrderItemId)
		setFulfillment(ctx, t.OrderId)
	}
}

// RetryTask 管理员重试一条挂起（或失败的非订单）任务。
// 上游余额不足：换新幂等键重新提交；长时间无结果：保留上游任务号继续轮询。
func RetryTask(ctx context.Context, id, adminID int64) *Err {
	t, ok := loadTask(ctx, id)
	if !ok {
		return fail(code.MailTaskNotFound)
	}
	if !retryable(t) {
		return fail(code.MailTaskNotRetryable)
	}
	repoll := t.Status == entity.MailTaskSuspended && t.UpstreamTaskId != "" && t.FailCode != plugin.MailErrInsufficientFunds
	var err error
	if repoll {
		_, err = globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = 'polling', attempts = 0, next_run_at = NOW(),
			submitted_at = NOW(), last_error = '', fail_code = '', actor_type = 'admin', actor_id = $2, updated_at = NOW()
			WHERE id = $1 AND status = 'suspended'`, id, adminID)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = 'queued', upstream_task_id = '', submit_seq = submit_seq + 1,
			attempts = 0, next_run_at = NOW(), submitted_at = NULL, finished_at = NULL, last_error = '', fail_code = '',
			actor_type = 'admin', actor_id = $2, updated_at = NOW()
			WHERE id = $1 AND status IN ('suspended','failed')`, id, adminID)
	}
	if err != nil {
		return failf(code.MailSaveFailed, "%v", err)
	}
	if t.OrderItemId > 0 {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'processing', fail_reason = '', updated_at = NOW()
			WHERE id = $1 AND status = 'suspended'`, t.OrderItemId)
		setFulfillment(ctx, t.OrderId)
	}
	hlog.CtxInfof(ctx, "mail task %s 管理员 %d 重试（repoll=%v）", t.TaskNo, adminID, repoll)
	KickTasks(ctx)
	return nil
}

func retryable(t *entity.MailTask) bool {
	return t.Status == entity.MailTaskSuspended || (t.Status == entity.MailTaskFailed && t.OrderItemId == 0)
}

// CancelTask 管理员放弃一条挂起的任务：订单行判失败并退款（上游确认没办成时用）。
func CancelTask(ctx context.Context, id, adminID int64, reason string) *Err {
	t, ok := loadTask(ctx, id)
	if !ok {
		return fail(code.MailTaskNotFound)
	}
	if t.Status != entity.MailTaskSuspended {
		return fail(code.MailTaskNotRetryable)
	}
	reason = nonEmpty(strings.TrimSpace(reason), "管理员取消")
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET status = 'cancelled', last_error = $2, actor_type = 'admin',
		actor_id = $3, finished_at = NOW(), updated_at = NOW() WHERE id = $1 AND status = 'suspended'`, id, truncate(reason, 500), adminID)
	if err != nil || tag.RowsAffected() == 0 {
		return fail(code.MailTaskNotRetryable)
	}
	if t.OrderItemId > 0 {
		failItem(ctx, t.OrderItemId, reason, true)
	}
	return nil
}

// TaskFilter 任务列表筛选。
type TaskFilter struct {
	TenantID  int64
	MailboxID int64
	Status    string
	Action    string
	Keyword   string
	Page      int
	Limit     int
}

// TaskView 任务（操作记录）。
type TaskView struct {
	entity.MailTask
	ActionLabel string `json:"action_label"`
	OrderNo     string `json:"order_no,omitempty"`
	TenantName  string `json:"tenant_name,omitempty"`
	Retryable   bool   `json:"retryable"`
	Cancellable bool   `json:"cancellable"`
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
	if f.MailboxID > 0 {
		where = append(where, "t.mailbox_id = "+arg(f.MailboxID))
	}
	if f.Status != "" {
		where = append(where, "t.status = "+arg(f.Status))
	}
	if f.Action != "" {
		where = append(where, "t.action = "+arg(f.Action))
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		p := arg("%" + strings.ToLower(kw) + "%")
		where = append(where, "(t.domain ILIKE "+p+" OR t.task_no ILIKE "+p+" OR t.upstream_task_id ILIKE "+p+")")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_tasks t WHERE `+cond, args...).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT t.* FROM mail_tasks t WHERE `+cond+
		` ORDER BY t.id DESC LIMIT `+itoa(limit)+` OFFSET `+itoa((page-1)*limit), args...)
	if err != nil {
		return []TaskView{}, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.MailTask])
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
		v := TaskView{MailTask: t, ActionLabel: ActionLabel(t.Action), OrderNo: nos[t.OrderId]}
		if f.TenantID == 0 {
			v.TenantName = names[t.TenantId]
			v.Retryable = retryable(&t)
			v.Cancellable = t.Status == entity.MailTaskSuspended
		}
		out = append(out, v)
	}
	return out, total
}
