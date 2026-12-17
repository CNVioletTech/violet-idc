package mail_service

import (
	"context"
	"sort"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cron"
	"Printf/backend_template/pkg/upstreamtask"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// RegisterJobs 把企业邮箱定时任务挂到调度器上（随应用统一启停）。返回登记成功的任务名。
//
//	mail_task_runner   每 20 秒   提交 / 轮询上游任务（付款、绑定域名后会先主动踢一次，这里兜底）
//	mail_auto_renew    每天 03:50 自动续费（扣余额，余额不足发提醒）
//	mail_expiry        每天 09:20 推进到期状态 + 到期提醒
//	mail_refresh       每天 04:30 对快到期 / 已过期的邮箱问一次上游
func RegisterJobs(s *cron.Scheduler) []string {
	if s == nil {
		return nil
	}
	jobs := []struct {
		name, spec string
		fn         func(ctx context.Context)
	}{
		{"mail_task_runner", "*/20 * * * * *", func(ctx context.Context) {
			if n := RunDueTasks(ctx); n > 0 {
				hlog.CtxInfof(ctx, "mail_task_runner: processed %d", n)
			}
		}},
		{"mail_auto_renew", "0 50 3 * * *", func(ctx context.Context) {
			r := RunAutoRenew(ctx)
			if r.Paid+r.Insufficient+r.Failed > 0 {
				hlog.CtxInfof(ctx, "mail_auto_renew: paid=%d insufficient=%d failed=%d", r.Paid, r.Insufficient, r.Failed)
			}
		}},
		{"mail_expiry", "0 20 9 * * *", func(ctx context.Context) {
			a := AdvanceStatuses(ctx)
			n := RunReminders(ctx)
			if a+n > 0 {
				hlog.CtxInfof(ctx, "mail_expiry: status_changed=%d reminders=%d", a, n)
			}
		}},
		{"mail_refresh", "0 30 4 * * *", func(ctx context.Context) { RefreshExpiring(ctx) }},
	}
	var names []string
	for _, j := range jobs {
		j := j
		// 任务运行器自己用 SKIP LOCKED 认领，可以多副本并行；其余的用 advisory lock 保证全局一份
		exclusive := j.name != "mail_task_runner"
		if err := s.AddJob(j.name, j.spec, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			defer func() {
				if r := recover(); r != nil {
					hlog.Errorf("%s panic: %v", j.name, r)
				}
			}()
			if exclusive {
				if dbReady() {
					upstreamtask.RunExclusive(ctx, globals.DB.Pool, "mail_job:"+j.name, func() { j.fn(ctx) })
				}
				return
			}
			j.fn(ctx)
		}); err != nil {
			hlog.Errorf("mail jobs: register %s failed: %v", j.name, err)
			continue
		}
		names = append(names, j.name)
	}
	return names
}

// RunReminders 发到期提醒，返回发了几条。档位默认 30 / 7 / 1 天，每个到期周期每档只发一次
// （mail_mailboxes.remind_stage 记最近发过的档；续费成功清零）。过期当天再发一条「已过期」（档位记 -1）。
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
	list, err := mailboxesWhere(ctx, `status IN ('active','expired') AND expires_at IS NOT NULL
		AND expires_at <= NOW() + make_interval(days => $1) ORDER BY expires_at LIMIT 2000`, maxDays)
	if err != nil {
		return 0
	}
	now := nowFn()
	sent := 0
	for _, m := range list {
		exp := time.Time(m.ExpiresAt)
		name := nonEmpty(m.UnicodeDomain, m.Domain)
		if exp.Before(now) {
			if m.RemindStage != -1 && markStage(ctx, m.Id, m.RemindStage, -1) {
				sendTenant(ctx, m.TenantId, EventExpired, "mail_expired", map[string]string{"domain": name, "expires_at": dateOf(exp)})
				sent++
			}
			continue
		}
		days := remainingDays(exp, now)
		stage := 0
		for _, st := range stages {
			if days <= st {
				stage = st
			}
		}
		if stage == 0 || m.RemindStage == -1 || (m.RemindStage > 0 && m.RemindStage <= stage) {
			continue
		}
		if markStage(ctx, m.Id, m.RemindStage, stage) {
			sendTenant(ctx, m.TenantId, EventExpiring, "mail_expiring", map[string]string{
				"domain": name, "days": itoa(days), "expires_at": dateOf(exp),
			})
			sent++
		}
	}
	return sent
}

// markStage 条件更新档位：多副本同时跑也只发一次。
func markStage(ctx context.Context, id int64, from, to int) bool {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET remind_stage = $3 WHERE id = $1 AND remind_stage = $2`, id, from, to)
	return err == nil && tag.RowsAffected() == 1
}

// AdvanceStatuses 按到期时间推进本地状态（active → expired → 过了保留期 closed），返回改了几条。
// 这是本地兜底；上游同步（SyncMailbox / RefreshExpiring）给的到期时间优先。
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
		{`UPDATE mail_mailboxes SET status = 'expired', updated_at = NOW() WHERE status = 'active' AND expires_at < NOW()`, nil},
		{`UPDATE mail_mailboxes SET status = 'closed', live = false, auto_renew = false, updated_at = NOW()
			WHERE status = 'expired' AND expires_at < NOW() - make_interval(days => $1)`, []any{s.GraceDays}},
	} {
		tag, err := globals.DB.Pool.Exec(ctx, q.sql, q.args...)
		if err != nil {
			hlog.CtxWarnf(ctx, "mail advance status: %v", err)
			continue
		}
		n += int(tag.RowsAffected())
	}
	return n
}
