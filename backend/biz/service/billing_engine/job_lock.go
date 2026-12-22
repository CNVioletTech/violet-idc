package billing_engine

import (
	"context"
	"fmt"
	"hash/fnv"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// runExclusive 用 Postgres 会话级 advisory lock 保证同名计费任务全局串行执行。
//
// 出账/扣费任务此前没有任何互斥：JobsEnabled 默认 true，每个副本都注册全部 cron，
// 同一时刻多副本各跑一遍 runInvoiceGeneration，事务外读到同一批未计费用量各自出账，
// 就是同一份用量向租户收两次钱；单副本下 cron 到点与管理端手动补跑重叠、或单次运行
// 超过调度间隔自我重叠，也会踩中同一竞态。invoice_no 带随机后缀，唯一约束反而兜不住。
//
// 抢到锁的一次真正执行，其余直接跳过（返回 false）。这是防重复出账/重复扣费的总闸；
// 各任务内部的条件更新（如 usage_records billed=false 守卫）是二次保险。
//
// 返回 true 表示 fn 已执行，false 表示因未抢到锁而跳过。
func runExclusive(ctx context.Context, name string, fn func()) bool {
	return runExclusiveTracked(ctx, name, TriggerCron, 0, fn)
}

// 触发方式与执行状态。写成常量而不是散落的字面量：
// 这些值要同时出现在写入、查询和前端三处。
const (
	TriggerCron   = "cron"
	TriggerManual = "manual"

	JobStatusSuccess int16 = 1
	JobStatusFailed  int16 = 2
	JobStatusSkipped int16 = 3
)

// runExclusiveTracked 在 runExclusive 的基础上把每次执行落库。
//
// 留痕放在这里而不是各任务内部：这是所有任务的唯一入口，
// 放在这里就不存在「某个任务忘了记」的可能。
//
// 跳过（没抢到锁）同样记一条：那是排查「为什么这次没跑」的关键证据。
// 不记的话现象是日志里什么都没有，跟任务压根没触发分辨不出来。
func runExclusiveTracked(ctx context.Context, name, trigger string, operatorID int64, fn func()) bool {
	return runExclusiveTrackedSkippable(ctx, name, trigger, operatorID, func() string { fn(); return "" })
}

// runExclusiveTrackedSkippable 同 runExclusiveTracked；fn 回非空表示任务自己判断这次跳过了（回的是原因），
// 执行记录记成跳过、写上原因（例如 order_timeout 碰上上一轮还没跑完）。
func runExclusiveTrackedSkippable(ctx context.Context, name, trigger string, operatorID int64, fn func() string) bool {
	started := time.Now()

	if globals.DB == nil || globals.DB.Pool == nil {
		hlog.CtxErrorf(ctx, "billing job %q: db not ready, skip", name)
		return false // 库都没连上，留痕也写不进去
	}
	conn, err := globals.DB.Pool.Acquire(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing job %q: acquire conn for lock failed: %v", name, err)
		recordJobRun(ctx, name, trigger, JobStatusFailed, started, operatorID,
			"获取数据库连接失败: "+err.Error())
		return false
	}
	defer conn.Release()

	key := jobLockKey(name)
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked); err != nil {
		hlog.CtxErrorf(ctx, "billing job %q: try advisory lock failed: %v", name, err)
		recordJobRun(ctx, name, trigger, JobStatusFailed, started, operatorID,
			"获取任务锁失败: "+err.Error())
		return false
	}
	if !locked {
		hlog.CtxWarnf(ctx, "billing job %q: another run holds the lock, skip this run", name)
		recordJobRun(ctx, name, trigger, JobStatusSkipped, started, operatorID,
			"同名任务正在执行，本次跳过")
		return false
	}
	// 必须在同一连接上解锁（advisory lock 是会话级）。
	defer func() {
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, key); err != nil {
			hlog.CtxErrorf(ctx, "billing job %q: advisory unlock failed: %v", name, err)
		}
	}()

	// panic 也要留痕并原样抛出：吞掉 panic 会让「任务其实每次都崩」
	// 在后台显示成一片正常。
	status, msg := JobStatusSuccess, ""
	defer func() {
		if r := recover(); r != nil {
			recordJobRun(ctx, name, trigger, JobStatusFailed, started, operatorID,
				fmt.Sprintf("panic: %v", r))
			panic(r)
		}
		recordJobRun(ctx, name, trigger, status, started, operatorID, msg)
	}()

	if reason := fn(); reason != "" {
		status, msg = JobStatusSkipped, reason
	}
	return true
}

// recordJobRun 写一条执行记录。失败只告警——留痕不该反过来影响任务本身。
func recordJobRun(ctx context.Context, name, trigger string, status int16,
	started time.Time, operatorID int64, msg string) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}
	dur := time.Since(started).Milliseconds()
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO job_runs
		  (job_name, trigger, status, started_at, finished_at, duration_ms, message, operator_id, created_at)
		VALUES ($1, $2, $3, $4, NOW(), $5, $6, $7, NOW())`,
		name, trigger, status, started, dur, msg, operatorID); err != nil {
		hlog.CtxWarnf(ctx, "billing job %q: 写执行记录失败: %v", name, err)
	}
}

// jobLockKey 把任务名映射为稳定的 int64 advisory-lock key，
// 加固定命名空间前缀降低与其它 advisory lock 撞键的概率。
func jobLockKey(name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("billing_engine:" + name))
	return int64(h.Sum64())
}
