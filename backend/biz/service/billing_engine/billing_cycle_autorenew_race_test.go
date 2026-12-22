package billing_engine

// 到期处理和客户开关自动续费的另外两种交错（2.6.3.1 C1、C2，E3b 没堵到的另一半；复核复现用例改写成正式测试）。
//
//   C1 重读时还开着、扣款那一步余额不够、这时客户已经关掉了自动续费：以前余额不足那一支不看 auto_renew，照样记扣款失败、
//      发「自动续费扣款失败」提醒、标欠费，把客户主动关了自动续费的机器推进欠费链。现在不记、不发、不标，下一轮按没开处理。
//   C2 重读时自动续费是关的、置过期那句写库之前客户刚打开：以前照样置过期、去上游停机，之后不再进自动续费名单，
//      客户刚打开的自动续费落空。现在置过期要求 NOT auto_renew，改不到留给下一轮，下一轮按开着扣费续上。
// 复用 billing_cycle_autorenew_off_test.go 的夹具。需要真实 PostgreSQL。

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
)

func TestCycleCheckAutoRenewTurnedOffDuringDeductNotOverdue(t *testing.T) {
	f := newAutoRenewOffFixture(t)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	siB, _ := f.inst("B", 10, expired)

	// 账户那一行被别的事务占着（比如客户正在提现 / 另一笔扣款），里面把余额改成 0、还没提交
	tx, err := globals.DB.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var pid int32
	if err := tx.QueryRow(f.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.ctx, `UPDATE asset_accounts SET balance = 0 WHERE id = $1`, f.acct); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { runBillingCycleCheck(f.ctx, autoRenewOffCfg); close(done) }()
	waitBlockedBy(t, f.ctx, pid, done) // 到期处理已重读（自动续费开着），扣款排在账户行锁后面
	// 客户这时关掉自动续费（提交了）
	if !repo.NewServiceInstanceRepo().SetAutoRenew(f.ctx, siB, f.tenant, false) {
		t.Fatal("关自动续费失败")
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	<-done

	var (
		bs       string
		ar       bool
		tried    bool
		notified bool
	)
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(billing_status, ''), auto_renew, extra ? 'auto_renew_tried_at', extra ? 'auto_renew_fail_notified'
		FROM service_instances WHERE id = $1`, siB).Scan(&bs, &ar, &tried, &notified)
	t.Logf("客户已关自动续费：auto_renew=%v billing_status=%q，记了扣款失败=%v，发了扣款失败提醒=%v", ar, bs, tried, notified)
	if bs == "overdue" || notified {
		t.Fatalf("客户已经关掉自动续费，不应再按「自动续费扣款失败」标欠费 / 发提醒：billing_status=%q notified=%v", bs, notified)
	}
}

func TestCycleCheckAutoRenewTurnedOnBeforeExpireRenews(t *testing.T) {
	f := newAutoRenewOffFixture(t)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	siB, _ := f.inst("B", 10, expired)
	f.one(`UPDATE service_instances SET auto_renew = false WHERE id = $1 RETURNING id`, siB)

	// 客户打开自动续费的那一句正在写（拿着行锁）、还没提交；到期处理重读到的还是「关」
	tx, err := globals.DB.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var pid int32
	if err := tx.QueryRow(f.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.ctx, `UPDATE service_instances SET auto_renew = true, updated_at = NOW() WHERE id = $1`, siB); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { runBillingCycleCheck(f.ctx, autoRenewOffCfg); close(done) }()
	waitBlockedBy(t, f.ctx, pid, done)
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	st, exp, charges, balance := f.state(siB)
	t.Logf("客户刚打开自动续费（余额 1000 够扣）：status=%d 到期 %s 扣款 %d 笔 余额 %s", st, exp.Local().Format("2006-01-02 15:04"), charges, balance)
	runBillingCycleCheck(f.ctx, autoRenewOffCfg) // 下一分钟
	st2, _, charges2, _ := f.state(siB)
	t.Logf("下一轮：status=%d 扣款 %d 笔", st2, charges2)
	if st2 == repo.ServiceInstanceStatusExpired && charges2 == 0 {
		t.Fatalf("客户在写库之前打开了自动续费、余额也够，却被置成已过期停机，之后也不会再自动续费")
	}
}
