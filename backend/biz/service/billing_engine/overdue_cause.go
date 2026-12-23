package billing_engine

// 付了钱以后欠费清不清、暂停解不解（2.6.3.1 第二轮复核 R2a、R2c、R2d、R2j），计费任务这一侧：
//   - 自动续费扣款成功那一句（autoRenewWriteTx）：和客户续费单（repo renewExtend）同一套判断；
//   - 付清账单、按量扣上以后的恢复（restoreOverdueInstances）：只清账单 / 用量引起的欠费，只解欠费暂停。
// 欠费起因怎么记见 repo/overdue_cause.go。

import (
	"context"
	"errors"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// autoRenewOutcome 自动续费扣款成功那一句实际改了什么（按锁住的那一刻的真实状态算）。
type autoRenewOutcome struct {
	resumed    bool   // 从暂停 / 过期拉回了运行中：要去上游解除暂停
	kept       string // 欠着费、没清的原因（R2c）
	alert      bool   // 没清的欠费起因不明，要人工核对
	legacyKept bool   // 清了欠费，但它是没有暂停标记的老暂停，没自动解封（R2j）
}

// autoRenewWriteTx 自动续费扣款以后、同一个事务里写回这一台（R2a、R2c、R2d、R2j）。
//
// 以前按扣款之前重读的状态写一句 CASE：欠费的一律回运行中（管理员暂停的也解封，R2a）；欠费不管什么起因都清
// （账单逾期停的机器自动续费一扣上就恢复了，R2c）；去不去上游解除暂停也按重读的那一刻判断——扣款排在账户行锁后面时，
// 06:00 的欠费检查把它暂停、当场停了上游，扣款成功以后本地回到运行中，上游却没人去解除暂停（钱扣了、机器停着，R2d）。
// 现在锁住这一台（FOR UPDATE，到期日还是这一轮读到的、自动续费还开着，否则连同扣款一起回滚），按这一刻的状态算：
//   - 欠费只清这台到期没续上引起的（repo.DecideOverdueOnRenew），没清的照旧欠着、起因改成剩下的；
//   - 只解欠费暂停（暂停标记是 overdue）；管理员、流量、下游暂停照旧；没有标记的老暂停不解封、发提醒；
//   - 已过期的（status=3）和客户续费单同一口径：管理员暂停期间到期的、没有暂停标记的老暂停到期的（R3-3）回到已暂停，
//     欠费没清的回到欠费暂停，其余回运行中；回到已暂停、欠费没清的，保留期从这一刻算（R3-4）。
//
// 调用方按返回的 resumed 去上游解除暂停。
func autoRenewWriteTx(ctx context.Context, tx pgx.Tx, siID, tenantID int64, expiresAt, newExpire, base time.Time, early bool) (autoRenewOutcome, error) {
	var (
		st          int16
		bs          string
		extra       map[string]any
		billingType string
	)
	err := tx.QueryRow(ctx, `
		SELECT status, COALESCE(billing_status, 'normal'), COALESCE(extra, '{}'::jsonb), COALESCE(billing_type, '')
		  FROM service_instances
		 WHERE id = $1 AND deleted_at IS NULL AND expires_at = $2 AND auto_renew
		   FOR UPDATE`, siID, expiresAt).Scan(&st, &bs, &extra, &billingType)
	if errors.Is(err, pgx.ErrNoRows) {
		return autoRenewOutcome{}, errExpiryChanged // 到期日刚被别的续费改过、或客户刚关掉自动续费：连同扣款一起回滚
	}
	if err != nil {
		return autoRenewOutcome{}, err
	}
	overdue := bs == "overdue" || bs == "grace_period"
	var dec repo.OverdueOnRenew
	if overdue {
		dec = repo.DecideOverdueOnRenew(ctx, tx, siID, tenantID, billingType, extra)
	}
	clear := !overdue || dec.Clear
	code := suspendCode(extra)

	var out autoRenewOutcome
	newStatus, newBS := st, bs
	resume, markOverdueSuspend, uncover := false, false, false
	switch {
	case st == 3:
		switch {
		case code == suspendreason.CodeAdmin:
			newStatus = 2
		case extra[repo.LegacySuspendKey] == true:
			// 没有暂停标记的老暂停到期了（R3-3）：回到已暂停、不自动解封，欠费清了（或本来不欠）的发提醒
			newStatus, out.legacyKept = 2, clear
		case !clear:
			newStatus, markOverdueSuspend = 2, true
		default:
			newStatus, resume = 1, true
		}
	case st == 2 && overdue && clear && code == suspendreason.CodeOverdue && repo.SuspensionCovered(extra):
		uncover = true // 欠费暂停之前下游自己就停着的：回到下游自己的暂停（和客户续费单同一口径）
	case st == 2 && overdue && clear && code == suspendreason.CodeOverdue:
		newStatus, resume = 1, true
	case st == 2 && overdue && clear && code == "":
		out.legacyKept = true
	}
	if overdue && clear {
		newBS = "normal"
	}
	if overdue && !clear {
		out.kept, out.alert = dec.Why, dec.Alert
	}
	out.resumed = newStatus == 1 && (st == 2 || st == 3)

	args := []any{siID, newExpire, base, newStatus, newBS, resume, markOverdueSuspend}
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	// 老暂停标记只在「已过期」时有用，续上以后一律删掉（R3-3）
	extraExpr := `(COALESCE(extra, '{}'::jsonb) - 'auto_renew_tried_at' - 'auto_renew_fail_notified' - '` + repo.LegacySuspendKey + `')`
	if clear {
		extraExpr = `(` + extraExpr + ` - 'overdue_since' - '` + repo.OverdueCausesKey + `' - '` + repo.OverdueRetainFromKey + `')`
	} else {
		causes, _ := sonic.MarshalString(dec.Causes)
		extraExpr = `jsonb_set(` + extraExpr + `, '{` + repo.OverdueCausesKey + `}', ` + arg(causes) + `::jsonb)`
	}
	if resume {
		extraExpr = `(` + extraExpr + ` - ` + arg(suspendreason.ExtraKey) + `::text)`
	}
	if uncover {
		extraExpr = repo.UncoverSuspensionSQL(extraExpr)
	}
	if markOverdueSuspend {
		extraExpr = `jsonb_set(` + extraExpr + `, ARRAY[` + arg(suspendreason.ExtraKey) + `::text], ` +
			arg(suspendreason.JSON(suspendreason.CodeOverdue, "")) + `::jsonb)`
	}
	if st == 3 && newStatus == 2 && !clear {
		// 已过期、欠费没清、回到已暂停：保留期从这一刻算（R3-4，同客户续费单）
		extraExpr = `jsonb_set(` + extraExpr + `, '{` + repo.OverdueRetainFromKey + `}', to_jsonb(NOW()))`
	}
	// 提前续、又有降配暂存的（#116 R5）：记下 extra.pending_defer，原到期时间过了由每分钟这一轮应用
	// （applyDeferredPendingSpecs）。
	if early {
		extraExpr += repo.DeferPendingSQL(arg(expiresAt))
	}
	if _, err := tx.Exec(ctx, `
		UPDATE service_instances
		SET expires_at = $2, next_billing_at = $2,
		    current_cycle_start = $3, current_cycle_end = $2,
		    status = $4, billing_status = $5,
		    suspended_at = CASE WHEN $6::boolean THEN NULL WHEN $7::boolean THEN NOW() ELSE suspended_at END,
		    extra = `+extraExpr+`,
		    updated_at = NOW()
		WHERE id = $1`, args...); err != nil {
		return autoRenewOutcome{}, err
	}
	return out, nil
}

// noteAutoRenewKept 自动续费扣上以后：欠费没清、老暂停没解封的打日志，要人工核对的发提醒（和客户续费单同一口径）。
func noteAutoRenewKept(ctx context.Context, siID int64, out autoRenewOutcome) {
	if out.kept != "" {
		if out.alert {
			alert.Moneyf(ctx, alert.ScenarioRenewOverdueKept, "实例 %d 自动续费已扣款，只延长了到期日，欠费未清除：%s", siID, out.kept)
		} else {
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 自动续费已扣款，只延长了到期日，欠费未清除、没解封：%s", siID, out.kept)
		}
	}
	if out.legacyKept {
		alert.Moneyf(ctx, alert.ScenarioRenewOverdueKept,
			"实例 %d 自动续费已扣款，欠费已清除，但因没有暂停原因记录（2.6.0.0 以前暂停的，可能是流量超额或管理员暂停的），"+
				"没有自动恢复运行。请人工核对，确认可以恢复的，在后台点击「恢复」", siID)
	}
}

// suspendCode extra.suspension.code；没有暂停标记是空串。
func suspendCode(extra map[string]any) string {
	s, _ := extra[suspendreason.ExtraKey].(map[string]any)
	c, _ := s["code"].(string)
	return c
}
