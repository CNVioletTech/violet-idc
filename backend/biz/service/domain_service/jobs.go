package domain_service

import (
	"context"
	"hash/fnv"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cron"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// RegisterJobs 把域名定时任务挂到调度器上（关机时调度器统一停）。返回登记成功的任务名。
//
//	domain_task_runner     每 20 秒   提交 / 轮询上游任务（付款后会先主动踢一次，这里兜底）
//	domain_contact_poll    每 5 分钟  查审核中的持有人模板
//	domain_auto_renew      每天 03:40 自动续费（扣余额，余额不足发提醒）
//	domain_expiry          每天 09:10 推进到期状态 + 到期提醒
//	domain_refresh         每天 04:20 对快到期 / 已过期的域名问一次上游
func RegisterJobs(s *cron.Scheduler) []string {
	if s == nil {
		return nil
	}
	jobs := []struct {
		name, spec string
		fn         func(ctx context.Context)
	}{
		{"domain_task_runner", "*/20 * * * * *", func(ctx context.Context) {
			if n := RunDueTasks(ctx); n > 0 {
				hlog.CtxInfof(ctx, "domain_task_runner: processed %d", n)
			}
		}},
		{"domain_contact_poll", "0 */5 * * * *", func(ctx context.Context) { PollPendingContacts(ctx) }},
		{"domain_auto_renew", "0 40 3 * * *", func(ctx context.Context) {
			r := RunAutoRenew(ctx)
			if r.Paid+r.Insufficient+r.Failed > 0 {
				hlog.CtxInfof(ctx, "domain_auto_renew: paid=%d insufficient=%d failed=%d", r.Paid, r.Insufficient, r.Failed)
			}
		}},
		{"domain_expiry", "0 10 9 * * *", func(ctx context.Context) {
			a := AdvanceStatuses(ctx)
			n := RunReminders(ctx)
			if a+n > 0 {
				hlog.CtxInfof(ctx, "domain_expiry: status_changed=%d reminders=%d", a, n)
			}
		}},
		{"domain_refresh", "0 20 4 * * *", func(ctx context.Context) { RefreshExpiring(ctx) }},
	}
	var names []string
	for _, j := range jobs {
		j := j
		// 任务运行器自己用 SKIP LOCKED 认领，可以多副本并行；其余的用 advisory lock 保证全局一份
		exclusive := j.name != "domain_task_runner"
		if err := s.AddJob(j.name, j.spec, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			defer func() {
				if r := recover(); r != nil {
					hlog.Errorf("%s panic: %v", j.name, r)
				}
			}()
			if exclusive {
				runExclusive(ctx, j.name, func() { j.fn(ctx) })
				return
			}
			j.fn(ctx)
		}); err != nil {
			hlog.Errorf("domain jobs: register %s failed: %v", j.name, err)
			continue
		}
		names = append(names, j.name)
	}
	return names
}

// runExclusive Postgres 会话级 advisory lock：同名任务全局只跑一份，抢不到直接跳过。
func runExclusive(ctx context.Context, name string, fn func()) {
	if !dbReady() {
		return
	}
	conn, err := globals.DB.Pool.Acquire(ctx)
	if err != nil {
		return
	}
	defer conn.Release()
	h := fnv.New64a()
	_, _ = h.Write([]byte("domain_job:" + name))
	key := int64(h.Sum64() & 0x7fffffffffffffff)
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked); err != nil || !locked {
		return
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key) }()
	fn()
}
