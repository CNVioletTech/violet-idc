// Package upstreamtask 「向上游提交 → 轮询结果」这类异步任务运行器的公共部分。
//
// 域名（biz/service/domain_service/tasks.go）和企业邮箱（biz/service/mail_service/tasks.go）
// 都是这个形态：任务表一行一次提交，状态 queued → running → polling → success / failed / suspended，
// 多副本用 FOR UPDATE SKIP LOCKED 认领，临时错误退避重试，长时间没结果挂起交人工。
// 这里放与具体业务表无关的部分：认领、退避间隔、轮询间隔、全局互斥的定时任务、进程标识。
// 状态迁移（成功作用到业务记录、失败退款、挂起通知）各业务自己写。
//
// 域名的运行器早于本包，暂时还是自己那一份同样的常量与函数（行为一致），以后可以改成调这里。
package upstreamtask

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"time"

	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// 运行器的默认参数（与域名一致，文档 docs/registrar-plugin.md §1.2、docs/mail-provider-plugin.md §1.2）。
const (
	ClaimBatch   = 20
	MaxAttempts  = 8                // 临时错误最多重试次数
	PollTimeout  = 72 * time.Hour   // 轮询这么久还没结果就挂起交人工
	StaleRunning = 5 * time.Minute  // running 超过这么久视为进程死了，放回队列
	ExecTimeout  = 90 * time.Second // 单个任务一次执行的超时
)

// Backoff 第 n 次重试的等待：30s、1m、2m、4m … 封顶 30 分钟。
func Backoff(n int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < n && d < 30*time.Minute; i++ {
		d *= 2
	}
	if d > 30*time.Minute {
		d = 30 * time.Minute
	}
	return d
}

// PollDelay 轮询间隔：刚提交的勤一点，越往后越慢（5 分钟内 20 秒、1 小时内 2 分钟、24 小时内 10 分钟、之后 30 分钟）。
func PollDelay(sinceSubmit time.Duration) time.Duration {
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

// WorkerID 本进程标识（主机名-进程号），写日志用。
var WorkerID = func() string {
	h, _ := os.Hostname()
	return fmt.Sprintf("%s-%d", h, os.Getpid())
}()

// RecoverStale 把进程中途死掉留下的 running 放回队列（有上游任务号的回到轮询）。
// table 是任务表名（代码里的常量，不接受外部输入），表里须有 status / upstream_task_id / locked_at / updated_at 列。
func RecoverStale(ctx context.Context, pool *pgxpool.Pool, table string) {
	_, _ = pool.Exec(ctx, `UPDATE `+table+`
		SET status = CASE WHEN upstream_task_id <> '' THEN 'polling' ELSE 'queued' END, updated_at = NOW()
		WHERE status = 'running' AND locked_at < NOW() - make_interval(secs => $1)`, int(StaleRunning.Seconds()))
}

// Claim 认领一批到期任务（queued / polling 且 next_run_at 已到），置 running 并返回整行。
// 多副本安全：FOR UPDATE SKIP LOCKED，同一条任务同一时刻只有一个进程拿到。
func Claim[T any](ctx context.Context, pool *pgxpool.Pool, table string, batch int) ([]T, error) {
	if batch <= 0 {
		batch = ClaimBatch
	}
	rows, err := pool.Query(ctx, `
		WITH due AS (
		    SELECT id FROM `+table+`
		     WHERE status IN ('queued','polling') AND (next_run_at IS NULL OR next_run_at <= NOW())
		     ORDER BY next_run_at NULLS FIRST, id
		     LIMIT $1 FOR UPDATE SKIP LOCKED)
		UPDATE `+table+` t SET status = 'running', locked_at = NOW(), updated_at = NOW()
		  FROM due WHERE t.id = due.id
		RETURNING t.*`, batch)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, postgres.RowToStructByNameLax[T])
}

// RunExclusive Postgres 会话级 advisory lock：同名任务全局只跑一份，抢不到直接跳过。
// name 建议带业务前缀（如 "mail_job:mail_auto_renew"）。
func RunExclusive(ctx context.Context, pool *pgxpool.Pool, name string, fn func()) {
	if pool == nil {
		return
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return
	}
	defer conn.Release()
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	key := int64(h.Sum64() & 0x7fffffffffffffff)
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked); err != nil || !locked {
		return
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key) }()
	fn()
}
