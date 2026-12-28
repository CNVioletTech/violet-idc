package mail_service

import (
	"context"
	"errors"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 续费 / 加用户 / 升级单付款时的核对，和云主机的续费单、升配单同一个道理（service_instance_service/change_guard.go）。
//
// 价钱是按开单那一刻的用户数、版本、剩余天数算的，付款可以晚很多：付款时限有半小时，传过付款凭证的还会再等财务几天。
// 中间邮箱变了，单上的价就不再对应现在这个邮箱。开单时用户数和版本本来就记在订单行上，到期日记进 settings.base_expires；
// 付款时在锁订单的同一个事务里比，不一样就不收，让客户重新下单。渠道已经把钱收了的不能拒，由 order_service 记成没算进订单。

func init() {
	service_instance_service.RegisterExtChangeChecker(CartKind, checkChangeOrder)
}

// expiryDrift 到期日差在这以内不算变：上游同步会把它改动几个小时，折算金额最多差一天。续费至少挪一年，不会漏。
const expiryDrift = 24 * time.Hour

type changePayItem struct {
	mailboxID, editionID int64
	action, baseExpires  string
	users, days          int
}

// checkChangeOrder 付款前核对订单里的邮箱变更行还能不能按原价付（没有这类行的回 Success）。在锁住订单行的事务里调。
func checkChangeOrder(ctx context.Context, tx pgx.Tx, orderID int64) int {
	rows, err := tx.Query(ctx, `SELECT mailbox_id, edition_id, action, COALESCE(settings->>'base_expires', ''), users, days
		FROM mail_order_items WHERE order_id = $1 AND action IN ('renew','add_users','upgrade') ORDER BY mailbox_id`, orderID)
	if err != nil {
		hlog.CtxErrorf(ctx, "mail check change order %d: %v", orderID, err)
		return code.SystemError
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (it changePayItem, err error) {
		err = row.Scan(&it.mailboxID, &it.editionID, &it.action, &it.baseExpires, &it.users, &it.days)
		return it, err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "mail check change order %d: %v", orderID, err)
		return code.SystemError
	}
	for _, it := range items {
		if rc := it.check(ctx, tx, orderID); rc != code.Success {
			hlog.CtxWarnf(ctx, "mail check change order %d: mailbox=%d %s 单不能再按原价付，code=%d", orderID, it.mailboxID, it.action, rc)
			return rc
		}
	}
	return code.Success
}

func (it changePayItem) check(ctx context.Context, tx pgx.Tx, orderID int64) int {
	broken := func(err error) int {
		hlog.CtxErrorf(ctx, "mail check change order %d: mailbox=%d: %v", orderID, it.mailboxID, err)
		return code.SystemError
	}
	// 同一个邮箱的两张单可能同时在付：后付的等前一张提交了再看
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mail_change_pay:' || $1::bigint::text, 0))`, it.mailboxID); err != nil {
		return broken(err)
	}
	// 付了钱、还没办到邮箱上的：邮箱还是旧样子，比了也不准。两张续费单不影响对方的价，不互相挡
	var busy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM mail_order_items i JOIN orders o ON o.id = i.order_id
		 WHERE i.mailbox_id = $1 AND i.order_id <> $2 AND i.action IN ('renew','add_users','upgrade')
		   AND NOT (i.action = 'renew' AND $3::text = 'renew')
		   AND (i.status IN ('queued','processing','suspended') OR (i.status = 'unpaid' AND o.status = 1)))`,
		it.mailboxID, orderID, it.action).Scan(&busy); err != nil {
		return broken(err)
	}
	if busy {
		return code.MailChangeInProgress
	}

	var (
		status  string
		users   int
		edition int64
		expires *time.Time
	)
	err := tx.QueryRow(ctx, `SELECT status, users, edition_id, expires_at FROM mail_mailboxes WHERE id = $1`, it.mailboxID).
		Scan(&status, &users, &edition, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return code.MailNotFound
	}
	if err != nil {
		return broken(err)
	}
	if !liveStatus(status) {
		return code.MailStatusInvalid
	}
	if users != it.users || edition != it.editionID {
		return code.MailOrderOutdated
	}
	if it.action == entity.MailActionRenew {
		return code.Success // 续费不管到期日变没变，都是接着往后加
	}
	var exp time.Time
	if expires != nil {
		exp = *expires
	}
	left := remainingDays(exp, nowFn())
	if status == entity.MailStatusExpired || left <= 0 {
		return code.MailExpired
	}
	base, err := time.Parse(time.RFC3339, it.baseExpires)
	if err != nil { // 升级到这个版本以前开的单没记到期日：剩余天数只会越来越少，变多了就是到期日往后挪了
		if left > it.days+1 {
			return code.MailOrderOutdated
		}
		return code.Success
	}
	if exp.Sub(base).Abs() >= expiryDrift {
		return code.MailOrderOutdated
	}
	return code.Success
}

// baseExpires 开单时邮箱的到期日，记进订单行给 checkChangeOrder 比。
func baseExpires(mb *entity.MailMailbox) string {
	if t := time.Time(mb.ExpiresAt); !t.IsZero() {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

// openOrderSQL 待支付的订单 o 现在还能付：没过付款时限，或者过了时限、传过付款凭证还在等财务确认（最多 repo.VoucherHoldDays 天）。
func openOrderSQL(o string) string {
	return `(` + o + `.status = 0 AND (` + o + `.expires_at IS NULL OR ` + o + `.expires_at > NOW() OR ` + repo.VoucherHeldOrderSQL(o) + `))`
}

// changeBusy 该邮箱有没有进行中的变更：还能付的待支付单、已付款还没出结果的、换绑在处理的。没有回 nil。
// 续费、加用户、升级互相按当时的用户数 / 版本算价，同一时刻只允许一个。提示里写明是哪张单、怎么办；查不了按「有」算。
func changeBusy(ctx context.Context, mailboxID int64) *Err {
	var (
		orderNo, action string
		unpaid, overdue bool
	)
	err := globals.DB.Pool.QueryRow(ctx, `SELECT o.order_no, i.action, o.status = 0, COALESCE(o.expires_at <= NOW(), false)
		FROM mail_order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.mailbox_id = $1 AND i.action IN ('renew','add_users','upgrade')
		  AND (i.status IN ('queued','processing','suspended')
		       OR (i.status = 'unpaid' AND (o.status = 1 OR `+openOrderSQL("o")+`)))
		ORDER BY i.id LIMIT 1`, mailboxID).Scan(&orderNo, &action, &unpaid, &overdue)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if hasBusy(ctx, mailboxID, entity.MailActionChangeDomain) {
			return failf(code.MailTaskBusy, "正在更换域名，办完以后再试")
		}
		return nil
	case err != nil:
		hlog.CtxErrorf(ctx, "mail changeBusy mailbox=%d: %v", mailboxID, err)
		return failf(code.MailTaskBusy, "暂时查不到有没有没办完的订单，请稍后再试")
	case unpaid && overdue:
		return failf(code.MailTaskBusy, "%s订单 %s 已提交付款凭证，正在等财务确认；不想等的话，可以先取消那张订单", ActionLabel(action), orderNo)
	case unpaid:
		return failf(code.MailTaskBusy, "%s订单 %s 还没付款，请先付款，或者取消那张订单", ActionLabel(action), orderNo)
	}
	return failf(code.MailTaskBusy, "%s订单 %s 正在处理，办完以后再试", ActionLabel(action), orderNo)
}
