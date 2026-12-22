package payment_service

// 2.6.3.1 路 1 付款 · 第三轮复核剩下的 P2（三-P2-1 提醒去重、三-P2-2 超时任务的锁）。
// 真连测试库；假支付插件见 pay_switch_channel_test.go（swPay）、pay_review2_regression_test.go（hookQueryPay）。

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/service/billing_engine"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"
)

// ---------------- 三-P2-1 提醒去重：「查不了网关、已放行」和「收到钱没入账」分开 ----------------

// 插件 a 停用时客户换 b 付，A 没问网关就被关掉、发了「查不了网关」那条；a 重新启用后 A 的回调到了，但金额对不上
// （钱收到了、没记进系统）。「收到钱没入账」这条要照发，不能被前一条的 24 小时去重吞掉；网关再推同一笔，这条 24 小时只一条。
func TestNotice_UnprobeableThenPaidUnsettled_BothSent(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_r3e_a"), e.newSwPay("t_r3e_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	if err := e.pm.SetEnabled(e.ctx, a.name, false); err != nil {
		t.Fatal(err)
	}
	if _, rc := e.payWith(b.name, oid); rc != code.OrderSuccess || e.paymentStatus(pa) != 3 {
		t.Fatalf("前提：a 停用时换 b 放行、A 关掉：rc=%d A=%d", rc, e.paymentStatus(pa))
	}
	orderNo := e.orderNo(oid)
	n1 := e.opsNoticeCount(orderNo)
	if n1 != 1 {
		t.Fatalf("前提：A 查不了网关、放行关掉时应发 1 条提醒，得到 %d", n1)
	}
	if err := e.pm.SetEnabled(e.ctx, a.name, true); err != nil {
		t.Fatal(err)
	}
	ok := handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "87.00")
	n2 := e.opsNoticeCount(orderNo)
	ok2 := handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "87.00")
	n3 := e.opsNoticeCount(orderNo)
	t.Logf("查不了网关后提醒 %d 条；A 收到 87（和 88 对不上）回调=%v → 提醒 %d 条；网关再推一次=%v → 提醒 %d 条", n1, ok, n2, ok2, n3)
	if ok || e.paymentStatus(pa) != 3 {
		t.Fatalf("前提：金额对不上不入账：回调=%v A=%d", ok, e.paymentStatus(pa))
	}
	if n2 != 2 {
		t.Fatalf("A 真收到钱却没入账，「收到钱没入账」那条应照发（共 2 条），得到 %d", n2)
	}
	if n3 != 2 {
		t.Fatalf("同一张单「收到钱没入账」24 小时只一条，网关重推后应仍是 2 条，得到 %d", n3)
	}
	var last string
	if cs := e.opsNoticeContents(orderNo); len(cs) > 0 {
		last = cs[len(cs)-1]
	}
	if !strings.Contains(last, "没入账") {
		t.Fatalf("第二条应是「收到钱没入账」：%q", last)
	}
}

// ---------------- 三-P2-2 超时任务的锁 ----------------

// 连接池只有 1 条（APP_DATABASE_MAX_CONNS=1）时超时任务也要跑完：锁不能整轮占着池子里的连接。
// 原来拿 advisory lock 的那条连接整轮占着，之后自己再也借不到连接，一直卡到 ctx 结束（定时任务的 ctx 不会结束）。
func TestCancelExpiredOrders_PoolOfOne_NoDeadlock(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_r3f_pool1")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid) // 名下有一张待支付单：问网关（没付）→ 取消，整条路都走一遍
	e.expireOrder(oid, "1 minute")
	small, err := postgres.New(globals.Cfg.Database.URL, postgres.MaxPoolSize(1))
	if err != nil {
		t.Fatal(err)
	}
	orig := globals.DB
	globals.DB = small
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	start := time.Now()
	n := order_service.CancelExpiredOrders(ctx)
	elapsed := time.Since(start)
	cancel()
	globals.DB = orig
	small.Close()
	t.Logf("连接池 1 条：返回 %d，用时 %s；订单 status=%d A status=%d", n, elapsed.Round(100*time.Millisecond), e.orderStatus(oid), e.paymentStatus(pa))
	if e.orderStatus(oid) != 2 || e.paymentStatus(pa) != 3 {
		t.Fatalf("连接池只有 1 条时超时任务应照常取消（订单 2、A 3），得到订单 %d、A %d，用时 %s",
			e.orderStatus(oid), e.paymentStatus(pa), elapsed.Round(100*time.Millisecond))
	}
	if elapsed > 5*time.Second {
		t.Fatalf("不该等到 ctx 快结束才完：用时 %s", elapsed.Round(100*time.Millisecond))
	}
}

// 网关故障时不能让一个坏渠道把一轮的时间耗光：同一轮里一个渠道查单出错一次，这一轮这个渠道其余的单不再问（按暂时查不清，
// 下一轮再问），排在后面、在好渠道上的过期订单当轮照常处理。原来坏渠道上每张单都要问一遍（网关卡住时一张等 15 秒），
// 一轮 5 分钟只够问 20 张左右，这些单每轮都排在最前面，后面的订单要等将近 24 小时才轮到。
func TestCancelExpiredOrders_BrokenChannel_AskedOncePerRound(t *testing.T) {
	e := newGwEnv(t)
	x, y := e.newSwPay("t_r3f_bad"), e.newSwPay("t_r3f_good")
	var xs []int64
	for i := 0; i < 3; i++ {
		oid := e.newOrder("88")
		e.mustPend(x.name, oid)
		e.expireOrder(oid, "30 minutes") // 先过期的排在前面
		xs = append(xs, oid)
	}
	oy := e.newOrder("88")
	py := e.mustPend(y.name, oy)
	e.expireOrder(oy, "5 minutes")
	x.setQueryErr(errors.New("gateway 502"))
	queried := func() int {
		x.mu.Lock()
		defer x.mu.Unlock()
		return len(x.queries)
	}

	q0 := queried()
	order_service.CancelExpiredOrders(e.ctx)
	q1 := queried()
	order_service.CancelExpiredOrders(e.ctx)
	q2 := queried()
	t.Logf("坏渠道上 3 张过期单：第一轮问了 %d 次、第二轮问了 %d 次；好渠道那张：订单 status=%d 支付单 status=%d",
		q1-q0, q2-q1, e.orderStatus(oy), e.paymentStatus(py))
	if e.orderStatus(oy) != 2 || e.paymentStatus(py) != 3 {
		t.Fatalf("好渠道上的过期订单当轮应取消：订单 %d、支付单 %d", e.orderStatus(oy), e.paymentStatus(py))
	}
	for _, oid := range xs {
		if e.orderStatus(oid) != 0 {
			t.Fatalf("坏渠道上的单查不清、没过 24 小时，这一轮不该取消：order=%d status=%d", oid, e.orderStatus(oid))
		}
	}
	if q1-q0 != 1 || q2-q1 != 1 {
		t.Fatalf("同一轮里坏渠道只该问 1 次（出错一次以后这一轮不再问；下一轮重新问 1 次），实际第一轮 %d 次、第二轮 %d 次", q1-q0, q2-q1)
	}
}

// 后台「补跑」order_timeout 正好碰上定时任务那一轮还在跑（卡在问网关）：要回明确的「上一轮还没跑完、这次跳过」，
// 执行记录记成跳过。原来等 2 秒后直接回成功、取消了 0 张，管理员以为补跑过了。
func TestOrderTimeoutManualRun_WhileRoundRunning_ReportsBusy(t *testing.T) {
	e := newGwEnv(t)
	a := e.newHookQueryPay("t_r3f_busy")
	oid := e.newOrder("88")
	e.mustPend(a.name, oid)
	e.expireOrder(oid, "1 minute")
	opID := e.userID
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM job_runs WHERE job_name = 'order_timeout' AND operator_id = $1`, opID)
	})
	lastRun := func() (int16, string) {
		var st int16
		var msg string
		_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT status, message FROM job_runs WHERE job_name = 'order_timeout' AND operator_id = $1 ORDER BY id DESC LIMIT 1`, opID).Scan(&st, &msg)
		return st, msg
	}

	started := make(chan struct{})
	a.hmu.Lock()
	a.block = make(chan struct{})
	blk := a.block
	a.onQuery = func() { close(started) }
	a.hmu.Unlock()
	done := make(chan struct{})
	go func() { order_service.CancelExpiredOrders(e.ctx); close(done) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		close(blk)
		t.Fatal("前提：定时任务那一轮应在查 A")
	}
	err := billing_engine.RunJob(e.ctx, "order_timeout", opID)
	st, msg := lastRun()
	close(blk)
	<-done
	t.Logf("上一轮还在跑时补跑：err=%v；执行记录 status=%d message=%q；第一轮跑完后订单 status=%d", err, st, msg, e.orderStatus(oid))
	if err == nil || !strings.Contains(err.Error(), "上一轮还没跑完") {
		t.Fatalf("补跑碰上正在跑的一轮应回明确的错误（上一轮还没跑完），得到 %v", err)
	}
	if st != billing_engine.JobStatusSkipped || msg == "" {
		t.Fatalf("执行记录应记成跳过并写明原因：status=%d message=%q", st, msg)
	}
	if e.orderStatus(oid) != 2 {
		t.Fatalf("第一轮查完（没付）应取消：status=%d", e.orderStatus(oid))
	}
	if err := billing_engine.RunJob(e.ctx, "order_timeout", opID); err != nil {
		t.Fatalf("上一轮跑完以后补跑应正常：%v", err)
	}
	if st, _ := lastRun(); st != billing_engine.JobStatusSuccess {
		t.Fatalf("正常补跑的执行记录应是成功：status=%d", st)
	}
}
