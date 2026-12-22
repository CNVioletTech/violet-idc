package service_instance_service

// 续费延长改成带旧值的条件更新（2.6.3.1 E3 + E9）。
//
// 以前 repo.renewExtend 先读到期日和状态、算好新到期日，再只按 id 整列写回：
//   - 两笔续费同时落到一台机器上（客户续费单、后台手工续费、另一张续费单），两边读到同一个旧到期日，
//     后写的覆盖先写的：客户付了两期只续上一期（E3）；
//   - 续费和到期处理同时：到期处理刚把它置成「已过期」并去上游停机，续费按读到的「运行中」只改了到期日，
//     实例停在「已过期」、到期日却在未来，上游也没解封（E3）；
//   - 后台手工续费比对完弹窗里的到期日、真正写库之前，别的续费改了到期日，照样再续一期（E9）。
//
// 现在写库带上读到的到期日和状态做条件更新，改不到就重读重算；后台手工续费带了弹窗里的到期日的，改不到就拒绝。
//
// 交错顺序靠一个不提交的事务先占住这一行（模拟另一笔正在写的续费 / 到期处理），等续费的写库语句排到它后面，
// 再提交——不靠 sleep 碰运气。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/billingcycle"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// rowHold 一个先改了某一行、还没提交的事务：别的语句要改这一行就得排在它后面。
type rowHold struct {
	t   *testing.T
	ctx context.Context
	tx  pgx.Tx
	pid int32
}

// holdRow 开事务、执行 sql（要改到目标行，拿到行锁），不提交。测试结束没放行的自动回滚。
func holdRow(t *testing.T, ctx context.Context, sql string, args ...any) *rowHold {
	t.Helper()
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h := &rowHold{t: t, ctx: ctx, tx: tx}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&h.pid); err != nil {
		t.Fatal(err)
	}
	if tag, err := tx.Exec(ctx, sql, args...); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("占住这一行失败: %v（改到 %d 行）", err, tag.RowsAffected())
	}
	return h
}

// waitBlocked 等到有 n 条语句排在这个事务后面（被它挡住；排在别的等待者后面的也算，行锁是一个接一个排的）。
func (h *rowHold) waitBlocked(n int) {
	h.t.Helper()
	var got int
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_ = globals.DB.Pool.QueryRow(h.ctx, `
			WITH RECURSIVE b(pid) AS (
			    SELECT pid FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
			    UNION
			    SELECT a.pid FROM pg_stat_activity a JOIN b ON b.pid = ANY(pg_blocking_pids(a.pid)))
			SELECT COUNT(*) FROM b`, h.pid).Scan(&got)
		if got >= n {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.t.Fatalf("等了 10 秒，排在后面的写库语句只有 %d 条（要 %d 条）", got, n)
}

func (h *rowHold) release() {
	h.t.Helper()
	if err := h.tx.Commit(h.ctx); err != nil {
		h.t.Fatal(err)
	}
}

func siExpiry(t *testing.T, ctx context.Context, id int64) (time.Time, int16) {
	t.Helper()
	var (
		e  time.Time
		st int16
	)
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT expires_at, status FROM service_instances WHERE id = $1`, id).Scan(&e, &st); err != nil {
		t.Fatal(err)
	}
	return e, st
}

func monthsAfter(base time.Time, n int) time.Time {
	for i := 0; i < n; i++ {
		base = billingcycle.Add(base, "monthly", 1)
	}
	return base
}

// 两笔续费同时落到同一台机器上：两期都要续上（E3）。
func TestRenewConcurrentBothExtend(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))
	base := time.Now().Add(10 * 24 * time.Hour).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2, next_billing_at = $2, billing_cycle = 'monthly' WHERE id = $1`, si.Id, base)

	// 另一笔写这一行的事务还没提交（只占住行锁，不改值）
	h := holdRow(t, ctx, `UPDATE service_instances SET updated_at = updated_at WHERE id = $1`, si.Id)
	var (
		wg sync.WaitGroup
		ok [2]bool
	)
	for i := range ok {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ok[i] = repo.NewServiceInstanceRepo().RenewServiceInstance(ctx, si.Id, "monthly", 1)
		}(i)
	}
	h.waitBlocked(2) // 两笔续费都读完了旧到期日、排在后面等着写
	h.release()
	wg.Wait()

	got, st := siExpiry(t, ctx, si.Id)
	want := monthsAfter(base, 2)
	t.Logf("两笔续费各 1 个月：返回 %v，到期 %s → %s（应到 %s），status=%d",
		ok, base.Format("2006-01-02"), got.Format("2006-01-02"), want.Format("2006-01-02"), st)
	if !ok[0] || !ok[1] {
		t.Fatalf("两笔续费都应成功，得到 %v", ok)
	}
	if !got.Equal(want) {
		t.Fatalf("客户付了两期，到期应延长两期到 %s，实际到 %s（丢了一期）", want.Format("2006-01-02 15:04"), got.Format("2006-01-02 15:04"))
	}
}

// 续费和到期处理同时：到期处理刚把它置成「已过期」（并去上游停了机），续费写库排在它后面。
// 续费要按「已过期」重算：回到运行中、去上游解除暂停；不能停在「已过期」、到期日却在未来（E3）。
// 走 provisionRenew（客户续费单付款后的那条路径）。
func TestRenewRacingExpiryKeepsStatusConsistent(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2, next_billing_at = $2, billing_cycle = 'monthly', auto_renew = false WHERE id = $1`, si.Id, base)

	// 到期处理（billing_cycle_check 没开自动续费那一支）正在把它置成已过期，还没提交
	h := holdRow(t, ctx, `UPDATE service_instances
		SET status = 3, extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{expired_since}', to_jsonb(NOW())), updated_at = NOW()
		WHERE id = $1 AND status <> 3 AND expires_at = $2`, si.Id, base)
	unsuspends := syncFakeCalls[VerbUnsuspend].Load()
	ord := &entity.Order{Id: 0, TenantId: f.tenant}
	item := &entity.OrderItem{Id: 0, ServiceInstanceId: zeronull.Int8(si.Id), Type: "renew", Quantity: 1,
		UnitPrice: "10.00", Amount: "10.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	done := make(chan error, 1)
	go func() { done <- provisionRenew(ctx, repo.NewServiceInstanceRepo(), ord, item) }()
	h.waitBlocked(1)
	h.release()
	if err := <-done; err != nil {
		t.Fatalf("续费应成功: %v", err)
	}

	got, st := siExpiry(t, ctx, si.Id)
	want := monthsAfter(base, 1)
	n := syncFakeCalls[VerbUnsuspend].Load() - unsuspends
	t.Logf("到期处理先置已过期、续费后写：status=%d，到期 %s（应到 %s），上游解除暂停 %d 次", st, got.Format("2006-01-02 15:04"), want.Format("2006-01-02 15:04"), n)
	if !got.Equal(want) {
		t.Fatalf("续费 1 个月应到 %s，实际 %s", want.Format("2006-01-02 15:04"), got.Format("2006-01-02 15:04"))
	}
	if st != repo.ServiceInstanceStatusActive {
		t.Fatalf("客户付了续费，到期日在未来，应回到运行中，实际 status=%d", st)
	}
	if n != 1 {
		t.Fatalf("到期处理已经去上游停了机，续费后应去上游解除暂停一次，实际 %d 次", n)
	}
}

// 后台手工续费带了弹窗里的到期日：比对完、写库之前客户的续费单先写进去了。
// 这次手工续费要拒绝（到期日变了，请刷新），不能在客户那一期上再白送一期，也不能把客户那一期盖掉（E9）。
func TestAdminRenewExpectedExpiryRacingRenewal(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))
	base := time.Now().Add(10 * 24 * time.Hour).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2, next_billing_at = $2, billing_cycle = 'monthly' WHERE id = $1`, si.Id, base)
	opened := formatTime(base) // 打开续费弹窗时看到的到期日

	// 客户的续费单正在写（到期日 +1 个月），还没提交
	customer := monthsAfter(base, 1)
	h := holdRow(t, ctx, `UPDATE service_instances SET expires_at = $2, next_billing_at = $2, updated_at = NOW() WHERE id = $1`, si.Id, customer)
	renews := syncFakeCalls[VerbRenew].Load()
	periods := int32(1)
	req := &service_instance.AdminRenewServiceInstanceReq{Id: si.Id, BillingCycle: 1, Periods: &periods}
	done := make(chan int, 1)
	go func() {
		c := app.NewContext(0)
		c.Request.Header.SetContentTypeBytes([]byte("application/json"))
		c.Request.SetBody([]byte(`{"billing_cycle":1,"periods":1,"expected_expire_at":"` + opened + `"}`))
		cc, _ := WithSyncNotice(ctx)
		_, rc := Get().AdminRenewServiceInstance(cc, c, req)
		done <- rc
	}()
	h.waitBlocked(1) // 手工续费已经比对过到期日（读到的还是旧的），写库排在客户那一笔后面
	h.release()
	rc := <-done

	got, _ := siExpiry(t, ctx, si.Id)
	n := syncFakeCalls[VerbRenew].Load() - renews
	t.Logf("手工续费 code=%d；到期 %s → %s（客户那一期到 %s），这次去上游续费同步 %d 次", rc, base.Format("2006-01-02"), got.Format("2006-01-02"), customer.Format("2006-01-02"), n)
	if rc != code.AdminRenewExpiryChanged {
		t.Fatalf("写库前到期日已被客户的续费改过，手工续费应拒绝（%d），得到 %d", code.AdminRenewExpiryChanged, rc)
	}
	if !got.Equal(customer) {
		t.Fatalf("到期日应停在客户续到的 %s，实际 %s", customer.Format("2006-01-02 15:04"), got.Format("2006-01-02 15:04"))
	}
	if n != 0 {
		t.Fatalf("手工续费被拒绝，不应去上游续费同步，实际 %d 次", n)
	}
}

// 后台手工续费带了弹窗里的到期日：比对完、写库之前到期处理把它置成了「已过期」，到期日没动（C3）。
// 以前一律回「到期日已被改过」（60528），管理员刷新后看到的到期日还是原来那个；现在按新状态再写一次：续上、回到运行中。
func TestAdminRenewExpectedExpiryRacingExpireOnly(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2, next_billing_at = $2, billing_cycle = 'monthly' WHERE id = $1`, si.Id, base)
	opened := formatTime(base)

	// 到期处理正在置过期（到期日不变），还没提交
	h := holdRow(t, ctx, `UPDATE service_instances SET status = 3, updated_at = NOW() WHERE id = $1`, si.Id)
	unsuspends := syncFakeCalls[VerbUnsuspend].Load()
	periods := int32(1)
	req := &service_instance.AdminRenewServiceInstanceReq{Id: si.Id, BillingCycle: 1, Periods: &periods}
	done := make(chan int, 1)
	go func() {
		c := app.NewContext(0)
		c.Request.Header.SetContentTypeBytes([]byte("application/json"))
		c.Request.SetBody([]byte(`{"billing_cycle":1,"periods":1,"expected_expire_at":"` + opened + `"}`))
		cc, _ := WithSyncNotice(ctx)
		_, rc := Get().AdminRenewServiceInstance(cc, c, req)
		done <- rc
	}()
	h.waitBlocked(1) // 手工续费读到的还是「运行中」，写库排在到期处理后面
	h.release()
	rc := <-done

	got, st := siExpiry(t, ctx, si.Id)
	t.Logf("手工续费 code=%d；到期 %s → %s，status=%d，上游解除暂停 %d 次", rc, base.Format("2006-01-02 15:04"), got.Format("2006-01-02 15:04"), st,
		syncFakeCalls[VerbUnsuspend].Load()-unsuspends)
	if rc != code.Success {
		t.Fatalf("到期日没变、只是状态变了，手工续费应重读后续上，得到 %d", rc)
	}
	if want := monthsAfter(base, 1); !got.Equal(want) || st != repo.ServiceInstanceStatusActive {
		t.Fatalf("应续到 %s、回到运行中，实际 %s status=%d", want.Format("2006-01-02 15:04"), got.Format("2006-01-02 15:04"), st)
	}
	if n := syncFakeCalls[VerbUnsuspend].Load() - unsuspends; n != 1 {
		t.Fatalf("从已过期回到运行中应去上游解除暂停 1 次，实际 %d 次", n)
	}
}
