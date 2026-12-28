package billing_engine

import (
	"context"
	"time"

	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/mq"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// runCouponExpiry 过期优惠券状态更新 (附录 B coupon_expiry)：1 可用 → 3 已过期
func runCouponExpiry(ctx context.Context, cfg *config.BillingConfig) {
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE coupons SET status = 3 WHERE status = 1 AND valid_to < NOW()`)
	if err != nil {
		hlog.CtxErrorf(ctx, "coupon_expiry: failed: %v", err)
		return
	}
	if tag.RowsAffected() > 0 {
		hlog.CtxInfof(ctx, "coupon_expiry: expired %d coupons", tag.RowsAffected())
	}
}

// runExpiryReminder 到期提醒 (附录 B expiry_reminder)：
// 对 7/3/1 天后到期的运行中实例发 service.expiring 事件（通知域消费后推送）。
// 同一实例同一天只发一次：以 extra->>'expiry_notified_on' 去重。
func runExpiryReminder(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()
	today := now.Format("2006-01-02")

	type expiringItem struct {
		siID, tenantID int64
		name           string
		expiresAt      time.Time
		days           int
	}

	for _, days := range []int{7, 3, 1} {
		// 按本地时区的自然日切天。Truncate(24h) 是按 UTC 绝对时间对齐，
		// 在 UTC+8 会切到本地 08:00，导致本地 00:00–08:00 到期的实例被归入前一天，
		// 提醒天数错一天。用 time.Date 取本地零点。
		target := now.AddDate(0, 0, days)
		dayStart := time.Date(target.Year(), target.Month(), target.Day(), 0, 0, 0, 0, target.Location())
		dayEnd := dayStart.AddDate(0, 0, 1)
		// 先原子"认领"（写标记并返回被认领行），避免多实例并发重复发送
		rows, err := globals.DB.Pool.Query(ctx, `
			UPDATE service_instances
			SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{expiry_notified_on}', to_jsonb($3::text)),
			    updated_at = NOW()
			WHERE deleted_at IS NULL AND status = 1
			  AND expires_at >= $1 AND expires_at < $2
			  AND COALESCE(extra->>'expiry_notified_on', '') <> $3
			RETURNING id, tenant_id, name, expires_at`, dayStart, dayEnd, today)
		if err != nil {
			hlog.CtxErrorf(ctx, "expiry_reminder: query %dd failed: %v", days, err)
			continue
		}
		var claimed []expiringItem
		for rows.Next() {
			var it expiringItem
			if err := rows.Scan(&it.siID, &it.tenantID, &it.name, &it.expiresAt); err == nil {
				it.days = days
				claimed = append(claimed, it)
			}
		}
		rows.Close()

		// 所在线路关了「续费」的实例（第三步一期）：提醒里写明「该线路已停止续费」，
		// 客户到期前就知道手动续费、自动续费都不会成功
		ids := make([]int64, 0, len(claimed))
		for _, it := range claimed {
			ids = append(ids, it.siID)
		}
		renewClosed := route_policy.RenewBlockedSet(ctx, ids)

		sent := 0
		for _, it := range claimed {
			payload := map[string]any{
				"service_instance_id": it.siID, "tenant_id": it.tenantID, "name": it.name,
				"expires_at": it.expiresAt.Unix(), "days_left": it.days,
			}
			if rn := renewClosed[it.siID]; rn != "" {
				payload["renew_disabled"] = true
				payload["route_name"] = rn
			}
			if publishBillingEvent(ctx, mq.SubjectServiceExpiring, payload) {
				sent++
				// 开放供货 API 的下游回调（商业版，见 commercial_pro.go）
				oemInstanceExpiring(ctx, it.tenantID, it.siID, it.name, it.expiresAt, it.days)
				continue
			}
			// 送达失败：回滚认领标记，下次运行重试（否则会"以为发过了"）
			if _, err := globals.DB.Pool.Exec(ctx, `
				UPDATE service_instances
				SET extra = extra - 'expiry_notified_on', updated_at = NOW()
				WHERE id = $1`, it.siID); err != nil {
				hlog.CtxWarnf(ctx, "expiry_reminder: rollback mark si=%d failed: %v", it.siID, err)
			}
		}
		if len(claimed) > 0 {
			hlog.CtxInfof(ctx, "expiry_reminder: %dd notified %d/%d", days, sent, len(claimed))
		}
	}
}

// lowBalanceMark 「这次跌破预警线已经提醒过」的标记，写在客户资金账户的 extra 里，值是提醒时间。
// 没有标记 = 还没提醒过（老数据、新客户都是这样）；充值回到线上时清掉。
const lowBalanceMark = "low_balance_reminded_at"

// lowBalanceTotalsCTE 每个客户的可用余额合计、生效的预警线、这次跌破提醒过没有。$1 = 全局阈值（关闭时传 0）。
// 有效阈值 eff = 租户自设值（> 0 时）否则全局值；eff <= 0 的租户不提醒。
// 标记看客户名下所有账户（包括停用的），停用一个账户不会让提醒重来一遍。
const lowBalanceTotalsCTE = `
	WITH t AS (
		SELECT a.tenant_id,
		       COALESCE(SUM(a.balance::numeric) FILTER (WHERE a.status = 1), 0) AS total,
		       MIN(a.id) FILTER (WHERE a.status = 1) AS first_account_id,
		       COALESCE(BOOL_OR(a.extra ? '` + lowBalanceMark + `'), false) AS reminded,
		       COALESCE(NULLIF(GREATEST(MAX(tn.balance_alert_threshold), 0), 0), $1::numeric) AS eff
		FROM asset_accounts a
		LEFT JOIN tenants tn ON tn.id = a.tenant_id
		GROUP BY a.tenant_id
	)`

// lowBalanceResetSQL 余额回到预警线上的客户清掉标记，下次跌破重新提醒。
// 预警线关着（eff <= 0）时不动标记：站长关了又开，不该把老客户再提醒一遍。
const lowBalanceResetSQL = lowBalanceTotalsCTE + `
	UPDATE asset_accounts x
	SET extra = x.extra - '` + lowBalanceMark + `', updated_at = NOW()
	FROM t
	WHERE x.tenant_id = t.tenant_id AND x.extra ? '` + lowBalanceMark + `'
	  AND t.first_account_id IS NOT NULL AND t.eff > 0 AND t.total >= t.eff`

// lowBalanceAlertSQL 挑这一轮要提醒的客户：低于预警线、这次跌破还没提醒过、名下有在用机器。
// 没有机器的客户余额低不影响什么（刚注册的余额就是 0），不提醒；以后买了机器仍低于预警线，那时再提醒。
const lowBalanceAlertSQL = lowBalanceTotalsCTE + `
	SELECT t.tenant_id, t.total::text, t.first_account_id, t.eff::text
	FROM t
	WHERE t.first_account_id IS NOT NULL AND t.eff > 0 AND t.total < t.eff AND NOT t.reminded
	  AND EXISTS (
		SELECT 1 FROM service_instances si
		WHERE si.tenant_id = t.tenant_id AND si.deleted_at IS NULL AND si.status = 1)
	ORDER BY t.tenant_id`

// runLowBalanceAlert 余额不足预警 (附录 B low_balance_alert)：
// 名下有在用机器、总可用余额低于预警线的客户发 account.low_balance 事件。
// 跌破一次只提醒一次，充值回到线上以后再重新算（#124 plug-05）。以前按天去重、而且外发成功才算提醒过，
// 没有外发渠道的客户每小时收一条站内信，余额一直为 0 的老客户永远收下去。
//
// 阈值：租户自己设了（tenants.balance_alert_threshold > 0）用自己的，否则用全局
// LOW_BALANCE_THRESHOLD。这一列早就有，以前任务只读全局值，租户设多少都不生效。
// 全局关着（<= 0）时任务照跑——自己设了阈值的租户仍然要提醒。
func runLowBalanceAlert(ctx context.Context, cfg *config.BillingConfig) {
	global := money.Parse(cfg.LowBalanceThreshold)
	globalArg := "0"
	if global.IsPositive() {
		globalArg = cfg.LowBalanceThreshold
	}
	if _, err := globals.DB.Pool.Exec(ctx, lowBalanceResetSQL, globalArg); err != nil {
		hlog.CtxErrorf(ctx, "low_balance_alert: reset recovered tenants failed: %v", err)
	}
	rows, err := globals.DB.Pool.Query(ctx, lowBalanceAlertSQL, globalArg)
	if err != nil {
		hlog.CtxErrorf(ctx, "low_balance_alert: query failed: %v", err)
		return
	}
	type alert struct {
		tenantID, accountID int64
		total, threshold    string
	}
	var alerts []alert
	for rows.Next() {
		var a alert
		if err := rows.Scan(&a.tenantID, &a.total, &a.accountID, &a.threshold); err == nil {
			alerts = append(alerts, a)
		}
	}
	rows.Close()

	reminded := 0
	for _, a := range alerts {
		// 站内信写进去就算提醒过。邮件短信发不出去要看通知日志去修渠道，不能靠下一小时再发一遍来补：
		// 那样站内信会一小时一条，发信服务器坏着时还会一小时对每个客户重试一次。
		if !publishBillingEventReach(ctx, mq.SubjectAccountLowBalance, map[string]any{
			"tenant_id": a.tenantID, "total_balance": money.Normalize(a.total),
			"threshold": money.Normalize(a.threshold),
		}).Reminded() {
			continue
		}
		reminded++
		if _, err := globals.DB.Pool.Exec(ctx, `
			UPDATE asset_accounts
			SET extra = (CASE WHEN jsonb_typeof(extra) = 'object' THEN extra ELSE '{}'::jsonb END)
			            || jsonb_build_object($2::text, $3::text),
			    updated_at = NOW()
			WHERE id = $1`, a.accountID, lowBalanceMark, time.Now().Format(time.RFC3339)); err != nil {
			hlog.CtxErrorf(ctx, "low_balance_alert: mark reminded tenant=%d failed: %v", a.tenantID, err)
		}
	}
	if len(alerts) > 0 {
		hlog.CtxInfof(ctx, "low_balance_alert: reminded %d/%d tenants", reminded, len(alerts))
	}
}

// publishBillingEvent 发布计费引擎事件，并同步把通知发给客户。
//
// 为什么同步发通知而不交给 MQ 订阅者：预警类通知量很小，而"是否真的送达"
// 必须立刻可知——调用方要据此决定写不写"已通知"去重标记。异步投递只能知道
// "已入队"，一旦渠道发送失败就会退回到老问题：标记已写、客户什么都没收到。
// 并发安全由调用方的原子认领 UPDATE 保证（同一行只会被一个实例领到）。
//
// MQ 仍然照发一份，供审计/外部集成等其它消费者使用，其成败不影响返回值。
func publishBillingEvent(ctx context.Context, subject string, payload map[string]any) bool {
	return publishBillingEventReach(ctx, subject, payload).Sent
}

// publishBillingEventReach 同 publishBillingEvent，返回站内信和外发各自的结果。
func publishBillingEventReach(ctx context.Context, subject string, payload map[string]any) notify_service.Reach {
	if envelope, err := mq.NewEventEnvelope(subject, subject, "billing_engine", "", payload); err == nil {
		if err := mq.PublishEnvelope(ctx, globals.MQClient, envelope); err != nil {
			hlog.CtxWarnf(ctx, "billing engine: publish %s event failed: %v", subject, err)
		}
	} else {
		hlog.CtxWarnf(ctx, "billing engine: build %s event failed: %v", subject, err)
	}

	raw, err := sonic.Marshal(payload)
	if err != nil {
		return notify_service.Reach{}
	}
	return notify_service.DispatchBillingEventReach(ctx, subject, raw)
}
