package service_instance_service

// 执行器认领的洞之二：同机两条任务（代码审查 2026-12-10 upgrade-01）。
//
// 「同一台机器同一时刻只跑一条」靠认领语句里的 NOT EXISTS（同实例没有 running）。两条认领语句同时执行时
// 互相看不见对方还没提交的 running，同一台机器的两条任务被同时认领、并发执行：两条续费同步都按同一个
// 上游到期日补差额，本地续 2 期，上游被续 4 期。
// 现在所有认领（立即执行的 kickTask、每分钟的执行器、各副本）在同一把事务级咨询锁下排队，
// 后一个认领一定看得见前一个已提交的 running。
//
// 插件用 provision_task_claim_test.go 的 claimRaceFake。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
)

// cr2DueRenews 同一台机器上两条到点的续费同步任务（各续 1 期，本地已续成 l0+2 月，上游还在 l0）。
func cr2DueRenews(t *testing.T) (f *chanFixture, a, b int64, ext string, l0 time.Time) {
	f = newLifecycleFixture(t)
	f.enablePlugin(claimRaceName)
	ep := f.endpoint(claimRaceName, true)
	crReset()
	si := f.buyActive(f.product(claimRaceName, ep))
	ext = crExt(si)
	l0 = time.Now().Add(240 * time.Hour).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, si.Id, l0.AddDate(0, 2, 0))
	ins := func() int64 {
		return f.id(`INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		                   next_run_at, request, result, last_error, actor_type, actor_id, created_at, updated_at)
			VALUES ($1, 0, $2, 'renew', 'failed', 1, 5, NOW() - INTERVAL '1 second',
			        '{"trigger":"renew","billing_cycle":"monthly","periods":1}'::jsonb, '{"upstream_called": true}'::jsonb,
			        'upstream timeout', 'system', 0, NOW(), NOW()) RETURNING id`, si.Id, si.TenantId)
	}
	a, b = ins(), ins()
	crMu.Lock()
	crDue[ext] = l0
	crSlow = 300 * time.Millisecond
	crMu.Unlock()
	return
}

// 同机两条任务：两个立即执行（kickTask → claimTask）同时认领同一台机器的两条任务，只能有一条认领到。
func TestConcurrentClaimTaskSameInstance(t *testing.T) {
	f, a, b, _, _ := cr2DueRenews(t)
	ctx := f.ctx
	both := 0
	for round := 0; round < 50; round++ {
		f.exec(`UPDATE provision_tasks SET status = 'failed', attempts = 1, locked_by = '', next_run_at = NOW() - INTERVAL '1 second'
			WHERE id IN ($1, $2)`, a, b)
		start := make(chan struct{})
		var wg sync.WaitGroup
		got := make([]bool, 2)
		for i, id := range []int64{a, b} {
			wg.Add(1)
			go func(i int, id int64) {
				defer wg.Done()
				<-start
				got[i] = claimTask(ctx, id) != nil
			}(i, id)
		}
		close(start)
		wg.Wait()
		if got[0] && got[1] {
			both++
		}
	}
	f.exec(`UPDATE provision_tasks SET status = 'cancelled', locked_by = '' WHERE id IN ($1, $2)`, a, b)
	if both > 0 {
		t.Fatalf("同一台机器的两条任务被同时认领：50 轮里有 %d 轮", both)
	}
}

// 同机两条任务，两个副本：副本 A 的认领刚把 a 改成 running、还没提交，副本 B 的执行器这时认领——
// 不能拿走同一台机器的 b。两条都执行完，上游一共只续 2 期（续到本地到期日）。
func TestRunnerClaimSameInstanceAcrossReplicas(t *testing.T) {
	f, a, b, ext, l0 := cr2DueRenews(t)
	ctx := f.ctx

	// 副本 A 的认领（和 claimTask / RunProvisionTasks 一样：先拿认领锁，再改 running），停在提交之前
	txA, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	if _, err := txA.Exec(ctx, taskClaimLockSQL); err != nil {
		t.Fatal(err)
	}
	if _, err := txA.Exec(ctx, `UPDATE provision_tasks SET status = 'running', locked_by = 'replica-A#1', locked_at = NOW(),
		started_at = COALESCE(started_at, NOW()), updated_at = NOW() WHERE id = $1 AND status = 'failed'`, a); err != nil {
		t.Fatal(err)
	}

	doneB := make(chan int, 1)
	go func() { doneB <- RunProvisionTasks(ctx) }() // 副本 B：真实执行器
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		var st string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM provision_tasks WHERE id = $1`, b).Scan(&st)
		if st == entity.TaskStatusRunning {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var running int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM provision_tasks WHERE id IN ($1, $2) AND status = 'running'`, a, b).Scan(&running)
	executeTask(ctx, f.task(a)) // 副本 A 执行它认领到的 a
	<-doneB
	if st := f.task(b).Status; st == entity.TaskStatusFailed {
		f.runTaskNow(b) // a 做完以后 b 才轮得到
	}

	crMu.Lock()
	paid, due := crPaid[ext], crDue[ext]
	crMu.Unlock()
	t.Logf("同一台机器同时 running 的任务 %d 条；上游一共续了 %d 期，上游到期 %s，本地到期 %s",
		running, paid, due.Format("2006-01-02"), l0.AddDate(0, 2, 0).Format("2006-01-02"))
	if running > 1 {
		t.Errorf("同一台机器上两条任务同时 running（同一台机器同一时刻只跑一条被绕过）")
	}
	if paid != 2 {
		t.Errorf("本地共续 2 期，上游应一共续 2 期，实际续了 %d 期", paid)
	}
	for _, id := range []int64{a, b} {
		if tk := f.task(id); tk.Status != entity.TaskStatusSucceeded {
			t.Errorf("任务 %d 应成功，得到 %s %s", id, tk.Status, tk.LastError)
		}
	}
}

// 认领锁被卡住的事务拿着（比如持锁的连接静默断开，服务端还以为它在）：这一轮认领等一小会儿就放弃、把连接还回去，
// 不会一直挂着——否则每分钟的执行器、每次立即执行都各占一个连接排队，约 20 分钟占满连接池，整个进程都卡住
// （2.6.0.2 exec 路复核 upgrade-01 新增单点）。锁放开以后下一轮照常认领。
func TestClaimGivesUpWhenClaimLockStuck(t *testing.T) {
	f, a, _, _, _ := cr2DueRenews(t)
	ctx := f.ctx
	old := taskClaimLockTimeout
	taskClaimLockTimeout = 300 * time.Millisecond
	t.Cleanup(func() { taskClaimLockTimeout = old })

	stuck, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			_ = stuck.Rollback(ctx)
		}
	}
	defer release()
	if _, err := stuck.Exec(ctx, taskClaimLockSQL); err != nil {
		t.Fatal(err)
	}
	base := globals.DB.Pool.Stat().AcquiredConns()

	start := time.Now()
	runner, kick := make(chan int, 1), make(chan bool, 1)
	go func() { runner <- RunProvisionTasks(context.Background()) }() // 执行器用的就是不带超时的 ctx
	go func() { kick <- claimTask(context.Background(), a) != nil }()
	var n int
	var kicked bool
	for got := 0; got < 2; got++ {
		select {
		case n = <-runner:
		case kicked = <-kick:
		case <-time.After(5 * time.Second):
			var waiting int
			_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND wait_event = 'advisory'`).Scan(&waiting)
			release() // 放开，让挂着的协程结束
			t.Fatalf("认领锁被卡住时，执行器 / 立即执行 5 秒还挂着不返回（排队等锁的会话 %d 个，本进程多占连接 %d 个）",
				waiting, globals.DB.Pool.Stat().AcquiredConns()-base)
		}
	}
	elapsed := time.Since(start)
	held := globals.DB.Pool.Stat().AcquiredConns() - base
	t.Logf("认领锁被卡住：执行器 %v 后返回、认领 %d 条，立即执行认领到=%v，返回后本进程多占连接 %d 个", elapsed.Truncate(time.Millisecond), n, kicked, held)
	if n != 0 || kicked {
		t.Fatalf("认领锁被别人拿着时不应认领到任务：执行器 %d 条，立即执行 %v", n, kicked)
	}
	if held > 0 {
		t.Fatalf("放弃以后应把连接还回去，还多占 %d 个", held)
	}

	release()
	runUntilSettled(f, a)
	if tk := f.task(a); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("锁放开以后下一轮应照常认领执行，得到 %s %s", tk.Status, tk.LastError)
	}
}

// 认领事务自己拿着锁卡住（客户端不再发任何东西，服务端看到的是「事务中空闲」）：服务端过 taskClaimIdleTimeout
// 把这个会话断掉，锁随之释放，别的认领照常进行，不用等 TCP 保活的两个小时。
func TestStuckClaimTransactionReleasedByServer(t *testing.T) {
	f, a, _, _, _ := cr2DueRenews(t)
	ctx := f.ctx
	oldLock, oldIdle := taskClaimLockTimeout, taskClaimIdleTimeout
	taskClaimLockTimeout, taskClaimIdleTimeout = 300*time.Millisecond, time.Second
	t.Cleanup(func() { taskClaimLockTimeout, taskClaimIdleTimeout = oldLock, oldIdle })

	stuck, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stuck.Rollback(context.Background()) }()
	if err := lockTaskClaims(ctx, stuck); err != nil { // 和 claimTx 开头一样拿到认领锁，然后卡住
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second) // 超过空闲上限

	done := make(chan struct{})
	go func() {
		defer close(done)
		runUntilSettled(f, a)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = stuck.Rollback(context.Background())
		<-done
		t.Fatal("卡住的认领事务 2 秒后还拿着认领锁，别的认领一直拿不到")
	}
	if tk := f.task(a); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("卡住的认领事务被服务端断开以后，任务应照常认领执行，得到 %s %s", tk.Status, tk.LastError)
	}
}
