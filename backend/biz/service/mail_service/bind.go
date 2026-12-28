package mail_service

import (
	"context"
	"errors"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 绑定 / 换绑域名。
//
//	待绑定域名（先买后绑）→ 绑定：邮箱进入「开通中」，建开通任务（复用订单行那条任务，换新幂等键）
//	已开通 → 换绑：服务商支持换绑（Features.ChangeDomain）才行，建换绑任务；不收费
//
// 绑定前先问服务商这个域名能不能开通（CheckDomain），不能的当场告诉客户。

// DomainCheckResult 绑定前的检查结果。
type DomainCheckResult struct {
	Domain        string `json:"domain"`
	UnicodeDomain string `json:"unicode_domain"`
	Available     bool   `json:"available"`
	Reason        string `json:"reason,omitempty"`
	// OnPlatform 域名在本平台（本账号）上；OneClickDNS = 开通后可以一键添加解析
	OnPlatform  bool `json:"on_platform"`
	OneClickDNS bool `json:"one_click_dns"`
}

func checkBindable(ctx context.Context, tenantID int64, mb *entity.MailMailbox, raw string) (*DomainCheckResult, *Provider, *Err) {
	ascii, uni, err := NormalizeDomain(raw)
	if err != nil {
		return nil, nil, failf(code.MailInvalidDomain, "%s 不是合法的域名", strings.TrimSpace(raw))
	}
	res := &DomainCheckResult{Domain: ascii, UnicodeDomain: uni}
	if ref, ok := lookupDomain(ctx, tenantID, ascii); ok {
		res.OnPlatform = true
		res.OneClickDNS = ref.DNS && ref.DefaultDNS && (ref.Active || ref.Pending)
	}
	if mb != nil && mb.Domain == ascii {
		return res, nil, failf(code.MailInvalidRequest, "邮箱已经绑定了 %s", uni)
	}
	if domainUsed(ctx, ascii, 0) {
		res.Reason = "已绑定了别的企业邮箱"
		return res, nil, nil
	}
	pname := ""
	if mb != nil {
		pname = mb.Provider
	}
	// 已开通的邮箱换绑域名算已有的（授权不可用时照常）；待绑定域名的绑定要向上游新开通，算新单（复查 smart-2）
	p, ok := providerFor(ctx, pname, mb != nil && liveStatus(mb.Status))
	if !ok {
		return res, nil, fail(code.MailProviderNotFound)
	}
	chk, err := p.P.CheckDomain(ctx, ascii)
	if err != nil {
		return res, p, failf(code.MailOperationFailed, "%v", err)
	}
	if chk != nil && !chk.Available {
		res.Reason = nonEmpty(chk.Reason, "服务商不允许这个域名开通")
		return res, p, nil
	}
	res.Available = true
	return res, p, nil
}

// CheckDomain 绑定前检查（客户端「绑定域名」输入框失焦时调）。
func CheckDomain(ctx context.Context, tenantID, mailboxID int64, raw string) (*DomainCheckResult, *Err) {
	mb, ok := loadMailbox(ctx, tenantID, mailboxID)
	if !ok {
		return nil, fail(code.MailNotFound)
	}
	res, _, e := checkBindable(ctx, tenantID, mb, raw)
	return res, e
}

// BindResult 绑定 / 换绑的结果。
type BindResult struct {
	TaskID  int64        `json:"task_id"`
	Action  string       `json:"action"` // create（开通）/ change_domain（换绑）
	Mailbox *MailboxView `json:"mailbox"`
}

// BindDomain 给邮箱绑定域名（待绑定 → 开通）或换绑（已开通 → 换域名）。
func BindDomain(ctx context.Context, tenantID, mailboxID int64, raw string, actor Actor) (*BindResult, *Err) {
	mb, ok := loadMailbox(ctx, tenantID, mailboxID)
	if !ok {
		return nil, fail(code.MailNotFound)
	}
	switch mb.Status {
	case entity.MailStatusPendingDomain:
	case entity.MailStatusActive:
		if hasBusy(ctx, mb.Id, entity.MailActionChangeDomain) {
			return nil, failf(code.MailTaskBusy, "已有换绑域名在处理中")
		}
	default:
		return nil, failf(code.MailStatusInvalid, "邮箱当前状态不能绑定域名")
	}
	res, p, e := checkBindable(ctx, tenantID, mb, raw)
	if e != nil {
		return nil, e
	}
	if !res.Available {
		return nil, failf(code.MailDomainUnavailable, "%s %s", res.UnicodeDomain, res.Reason)
	}
	if mb.Status == entity.MailStatusActive {
		if !featuresOf(ctx, p).ChangeDomain {
			return nil, failf(code.MailFeatureUnsupported, "「%s」不支持已开通的邮箱换绑域名", providerTitle(mb.Provider))
		}
		id, err := createChangeDomainTask(ctx, mb, res, actor)
		if err != nil {
			return nil, failf(code.MailSaveFailed, "%v", err)
		}
		KickTasks(ctx)
		v, _ := GetMailbox(ctx, tenantID, mb.Id)
		return &BindResult{TaskID: id, Action: entity.MailActionChangeDomain, Mailbox: v}, nil
	}
	id, e := bindPending(ctx, mb, res, actor)
	if e != nil {
		return nil, e
	}
	KickTasks(ctx)
	v, _ := GetMailbox(ctx, tenantID, mb.Id)
	return &BindResult{TaskID: id, Action: entity.MailActionCreate, Mailbox: v}, nil
}

// bindPending 待绑定 → 开通中：邮箱写上域名（唯一约束防并发抢同一个域名），订单行 queued，建 / 复用开通任务。
func bindPending(ctx context.Context, mb *entity.MailMailbox, res *DomainCheckResult, actor Actor) (int64, *Err) {
	items := loadItems(ctx, `SELECT `+itemCols+` FROM mail_order_items WHERE mailbox_id = $1 AND action = 'create'
		AND status = 'awaiting_domain' ORDER BY id DESC LIMIT 1`, mb.Id)
	if len(items) == 0 {
		return 0, failf(code.MailStatusInvalid, "找不到这个邮箱待开通的订单")
	}
	it := &items[0]
	var taskID int64
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE mail_mailboxes SET domain = $2, unicode_domain = $3, status = 'opening', live = true,
			fail_reason = '', updated_at = NOW() WHERE id = $1 AND status = 'pending_domain'`, mb.Id, res.Domain, res.UnicodeDomain)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errBindRace
		}
		if _, err := tx.Exec(ctx, `UPDATE mail_order_items SET domain = $2, status = 'queued', fail_reason = '',
			settings = jsonb_set(settings, '{unicode_domain}', to_jsonb($3::text)), updated_at = NOW() WHERE id = $1`,
			it.Id, res.Domain, res.UnicodeDomain); err != nil {
			return err
		}
		req := taskRequest(it, mb)
		req["domain"] = res.Domain
		// 之前绑过一个不能用的域名：复用那条任务，换新幂等键重新提交
		err = tx.QueryRow(ctx, `UPDATE mail_tasks SET domain = $2, request = $3::jsonb, status = 'queued', upstream_task_id = '',
			submit_seq = submit_seq + 1, attempts = 0, next_run_at = NOW(), submitted_at = NULL, finished_at = NULL,
			last_error = '', fail_code = '', actor_type = $4, actor_id = $5, updated_at = NOW()
			WHERE order_item_id = $1 AND status IN ('failed','cancelled') RETURNING id`,
			it.Id, res.Domain, jsonStr(req), actor.Type, actor.ID).Scan(&taskID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO mail_tasks (task_no, tenant_id, mailbox_id, order_item_id, order_id, provider, action,
			domain, status, request, next_run_at, actor_type, actor_id, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,'create',$7,'queued',$8::jsonb,NOW(),$9,$10,NOW(),NOW()) RETURNING id`,
			newTaskNo(), mb.TenantId, mb.Id, it.Id, it.OrderId, mb.Provider, res.Domain, jsonStr(req), actor.Type, actor.ID).Scan(&taskID)
	})
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return 0, failf(code.MailDomainInUse, "%s 已绑定了别的企业邮箱", res.UnicodeDomain)
		}
		if errors.Is(err, errBindRace) {
			return 0, failf(code.MailStatusInvalid, "邮箱状态已变化，请刷新")
		}
		hlog.CtxErrorf(ctx, "mail bind %d %s: %v", mb.Id, res.Domain, err)
		return 0, failf(code.MailSaveFailed, "%v", err)
	}
	setFulfillment(ctx, it.OrderId)
	return taskID, nil
}

var errBindRace = errors.New("mailbox status changed")

// createChangeDomainTask 换绑任务（不挂订单）。新域名写在任务上，成功后才改到邮箱。
func createChangeDomainTask(ctx context.Context, mb *entity.MailMailbox, res *DomainCheckResult, actor Actor) (int64, error) {
	var id int64
	req := map[string]any{"old_domain": mb.Domain, "unicode_domain": res.UnicodeDomain}
	err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO mail_tasks (task_no, tenant_id, mailbox_id, provider, action, domain, status,
		request, next_run_at, actor_type, actor_id, created_at, updated_at)
		VALUES ($1,$2,$3,$4,'change_domain',$5,'queued',$6::jsonb,NOW(),$7,$8,NOW(),NOW()) RETURNING id`,
		newTaskNo(), mb.TenantId, mb.Id, mb.Provider, res.Domain, jsonStr(req), actor.Type, actor.ID).Scan(&id)
	return id, err
}

// hasBusy 该邮箱有没有同类任务在处理中。
func hasBusy(ctx context.Context, mailboxID int64, actions ...string) bool {
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_tasks WHERE mailbox_id = $1 AND action = ANY($2)
		AND status IN ('queued','running','polling','suspended')`, mailboxID, actions).Scan(&n); err != nil {
		hlog.CtxErrorf(ctx, "mail hasBusy mailbox=%d: %v", mailboxID, err)
		return true // 查不了按有任务在处理算，稍后再试
	}
	return n > 0
}
