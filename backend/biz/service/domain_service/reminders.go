package domain_service

import (
	"context"
	"sort"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 到期提醒与本地状态推进（每天跑）：
//   - 提醒档位默认 30 / 7 / 1 天，每个到期周期每档只发一次（domain_names.remind_stage 记最近发过的档）；
//     续费成功会把档位清零，下一个周期重新提醒。过期当天再发一条「已过期」（档位记 -1）。
//   - 状态按到期时间推：active → expired（宽限期内可直接续费）→ redemption（只能赎回）→ deleted。
//     这是本地兜底；上游同步（SyncDomain / RefreshExpiring）给的状态优先。

// RunReminders 发到期提醒，返回发了几条。
func RunReminders(ctx context.Context) int {
	if !dbReady() {
		return 0
	}
	s := LoadSettings(ctx)
	stages := append([]int(nil), s.ReminderDays...)
	sort.Sort(sort.Reverse(sort.IntSlice(stages)))
	maxDays := 0
	if len(stages) > 0 {
		maxDays = stages[0]
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_names WHERE status IN ('active','expired') AND expires_at IS NOT NULL
		AND expires_at <= NOW() + make_interval(days => $1) ORDER BY expires_at LIMIT 2000`, maxDays)
	if err != nil {
		return 0
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.Domain])
	if err != nil {
		return 0
	}
	now := nowFn()
	sent := 0
	for _, d := range list {
		exp := time.Time(d.ExpiresAt)
		if exp.Before(now) {
			if d.RemindStage != -1 {
				if markStage(ctx, d.Id, d.RemindStage, -1) {
					sendTenant(ctx, d.TenantId, EventExpired, "domain_expired", map[string]string{"name": domainLabel(&d, d.Name), "expires_at": dateOf(exp)})
					sent++
				}
			}
			continue
		}
		days := int(exp.Sub(now).Hours()/24) + 1
		// 落在哪一档：剩余天数 ≤ 档位里最小的那个能覆盖的
		stage := 0
		for _, st := range stages {
			if days <= st {
				stage = st
			}
		}
		if stage == 0 {
			continue
		}
		// 已经发过同档或更近的档（数字更小）就不再发
		if d.RemindStage > 0 && d.RemindStage <= stage {
			continue
		}
		if d.RemindStage == -1 {
			continue
		}
		if markStage(ctx, d.Id, d.RemindStage, stage) {
			sendTenant(ctx, d.TenantId, EventExpiring, "domain_expiring", map[string]string{
				"name": domainLabel(&d, d.Name), "days": itoa(days), "expires_at": dateOf(exp),
			})
			sent++
		}
	}
	return sent
}

// markStage 条件更新档位：多副本同时跑也只发一次。
func markStage(ctx context.Context, id int64, from, to int) bool {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET remind_stage = $3 WHERE id = $1 AND remind_stage = $2`, id, from, to)
	return err == nil && tag.RowsAffected() == 1
}

// AdvanceStatuses 按到期时间推进本地状态，返回改了几条。
func AdvanceStatuses(ctx context.Context) int {
	if !dbReady() {
		return 0
	}
	s := LoadSettings(ctx)
	n := 0
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE domain_names SET status = 'expired', updated_at = NOW() WHERE status = 'active' AND expires_at < NOW()`, nil},
		{`UPDATE domain_names SET status = 'redemption', updated_at = NOW() WHERE status = 'expired'
			AND expires_at < NOW() - make_interval(days => $1)`, []any{s.GraceDays}},
		{`UPDATE domain_names SET status = 'deleted', live = false, auto_renew = false, updated_at = NOW() WHERE status = 'redemption'
			AND expires_at < NOW() - make_interval(days => $1)`, []any{s.GraceDays + s.RedemptionDays}},
	} {
		tag, err := globals.DB.Pool.Exec(ctx, q.sql, q.args...)
		if err != nil {
			hlog.CtxWarnf(ctx, "domain advance status: %v", err)
			continue
		}
		n += int(tag.RowsAffected())
	}
	return n
}

// RefreshExpiring 对过期 / 赎回期 / 7 天内到期的域名问一次上游（每轮最多 100 个，最久没同步的先）。
// 客户可能在别处续过费，或上游提前进了赎回期，以上游为准。
func RefreshExpiring(ctx context.Context) int {
	if !dbReady() {
		return 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_names WHERE status IN ('active','expired','redemption')
		AND expires_at IS NOT NULL AND expires_at <= NOW() + INTERVAL '7 days'
		AND (last_synced_at IS NULL OR last_synced_at < NOW() - INTERVAL '20 hours')
		ORDER BY last_synced_at NULLS FIRST LIMIT 100`)
	if err != nil {
		return 0
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.Domain])
	if err != nil {
		return 0
	}
	n := 0
	for i := range list {
		d := &list[i]
		r, ok := registrarForExisting(ctx, d.Registrar)
		if !ok {
			continue
		}
		info, err := r.P.Describe(ctx, d.Name)
		if err != nil {
			hlog.CtxWarnf(ctx, "domain refresh %s: %v", d.Name, err)
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET last_synced_at = NOW() WHERE id = $1`, d.Id)
			continue
		}
		applyInfo(ctx, d, info)
		n++
	}
	return n
}
