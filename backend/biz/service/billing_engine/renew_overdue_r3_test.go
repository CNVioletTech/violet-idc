package billing_engine

// 第三轮复核追加修（2.6.3.1 R3-1、R3-3、R3-4），计费侧。借用 overdueRenewFix（renew_clears_overdue_test.go）。
//
//   R3-1 付续费单判断「租户还有和这台有关的逾期账单」、决定不清欠费以后，写库之前那张账单刚好被付清、付清账单的恢复也跑完了：
//        以前照样写进「起因 invoice」，租户之后没有没付的账单、恢复不会再跑，机器一直挂着欠费，宽限期满被停、保留期满被删。
//   R3-3 没有暂停标记的老暂停（2.6.0.0 以前停的），先到期、再付续费单（或自动续费扣上）：以前到期时被当成欠费暂停，
//        续费走「已过期 → 运行中」，照样解封、不发提醒。和 R2j（到期前付）同一口径：不自动解封，发提醒。
//   R3-4 06:00 欠费检查第 3 步按 suspended_at 算保留期、不看暂停原因：管理员 / 流量暂停的机器一欠费，第二天就被终止、
//        上游被删。现在保留期一律从欠费开始算（欠费暂停的从欠费暂停那一刻，别的原因暂停的从标欠费那一刻）；
//        管理员暂停期间到期、欠费没清的机器付了续费单回到已暂停，保留期从回到已暂停那一刻算，不会反而被终止。
// 需要真实 PostgreSQL。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// payAsync 同 f.pay，出错返回 error（在别的 goroutine 里跑，不能 t.Fatal）。
func (f *overdueRenewFix) payAsync(siID int64) error {
	orderRepo := repo.NewOrderRepo()
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("R3%d", time.Now().UnixNano()), Type: "renew", Status: 0,
		TotalAmount: "10.00", DiscountAmount: "0.00", PayableAmount: "10.00", PaidAmount: "0.00",
		ExpiresAt: types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute))}
	item := &entity.OrderItem{ProductId: f.pid, ProductName: "ovr", Quantity: 1, UnitPrice: "10.00", Amount: "10.00",
		Type: "renew", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly"), ServiceInstanceId: zeronull.Int8(siID)}
	if !orderRepo.CreateOrderWithItems(f.ctx, ord, []*entity.OrderItem{item}) {
		return fmt.Errorf("建续费单失败")
	}
	f.orders = append(f.orders, ord.Id)
	if !orderRepo.MarkPaid(f.ctx, ord.Id, "alipay", "10.00") {
		return fmt.Errorf("续费单标记已付失败")
	}
	return service_instance_service.ProvisionFromOrder(f.ctx, ord.Id)
}

// R3-1：付续费单的同时，和这台有关的逾期账单被付清、付清账单的恢复对这台写回了原样的起因（renew，到期没续上的保留）。
// 交错是模拟的：另一个事务先锁住实例行，等续费那边卡在这一台上，再在这个事务里付清账单、写入恢复对这台的效果，提交。
func TestRenewRacingRelatedInvoicePaidClearsOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, ext := f.inst("r31", time.Now().Add(-time.Hour).Truncate(time.Second))
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 余额 0：扣不上 → 欠费，起因 renew
	f.exec(`UPDATE service_instances SET auto_renew = false WHERE id = $1`, si)
	inv := f.invoice(2, time.Now().Add(-48*time.Hour), si)
	if c := f.causes(si); c != `{"renew": true}` {
		t.Fatalf("前置不成立：起因应是 renew，得到 %s", c)
	}

	tx, err := globals.DB.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(f.ctx, `SELECT 1 FROM service_instances WHERE id = $1 FOR UPDATE`, si); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- f.payAsync(si) }()
	var waiting string
	for i := 0; i < 200 && waiting == ""; i++ {
		time.Sleep(50 * time.Millisecond)
		_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(string_agg(query, ' || '), '') FROM pg_stat_activity
			WHERE datname = current_database() AND state = 'active' AND wait_event_type = 'Lock'
			  AND query ILIKE '%service_instances%'`).Scan(&waiting)
	}
	if waiting == "" {
		_ = tx.Rollback(f.ctx)
		<-done
		t.Fatal("前置不成立：没等到续费卡在这一台上")
	}
	t.Logf("续费卡在这一台上：%.100s…", strings.Join(strings.Fields(waiting), " "))
	if _, err := tx.Exec(f.ctx, `UPDATE invoices SET status = 1, paid_amount = total_amount, updated_at = NOW() WHERE id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.ctx, `UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_causes}', '{"renew": true}'::jsonb),
		updated_at = NOW() WHERE id = $1`, si); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("续费单开通失败: %v", err)
	}
	st, bs, _ := f.state(si)
	t.Logf("续费单、账单都付了：status=%d billing_status=%q 起因=%q", st, bs, f.causes(si))
	if bs != "normal" {
		t.Errorf("续费单和那张账单都付了，欠费应清掉，得到 %q（起因 %s）：之后不会再有恢复来清，宽限期满会被停、保留期满被删", bs, f.causes(si))
	}
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_since}', to_jsonb(NOW() - interval '4 days')) WHERE id = $1`, si)
	s0 := renewFakeCount("suspend", ext)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	if st2, _, _ := f.state(si); st2 != repo.ServiceInstanceStatusActive || renewFakeCount("suspend", ext) != s0 {
		t.Errorf("欠费检查不应再停这台：status=%d 上游暂停 %d 次", st2, renewFakeCount("suspend", ext)-s0)
	}
}

// legacySuspended 一台没有暂停标记的老暂停（2.6.0.0 以前流量超额停的），到期没续上又欠了费（起因 renew），关着自动续费。
func (f *overdueRenewFix) legacySuspended(name string) (int64, string) {
	si, ext := f.inst(name, time.Now().Add(-time.Hour).Truncate(time.Second))
	f.exec(`UPDATE service_instances SET status = 2, auto_renew = false, suspended_at = NOW() - interval '3 days', billing_status = 'overdue',
	        extra = jsonb_build_object('traffic_over_action_done', 'suspend', 'overdue_since', to_jsonb(NOW() - interval '1 day'),
	                                   'overdue_causes', '{"renew": true}'::jsonb) WHERE id = $1`, si)
	return si, ext
}

// R3-3：老暂停先到期（status=3），再付续费单：不自动解封、发提醒（和到期前付的 R2j 同一口径）。
func TestRenewLegacyUnmarkedSuspendExpiredNotResumed(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, ext := f.legacySuspended("r33")
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 关着自动续费、已到期 → 标过期
	if st, _, _ := f.state(si); st != repo.ServiceInstanceStatusExpired {
		t.Fatalf("前置不成立：应被标成已过期，得到 status=%d", st)
	}
	alerts := keptAlerts(t)
	un0 := renewFakeCount("unsuspend", ext)
	f.pay(si)
	st, bs, _ := f.state(si)
	un, n := renewFakeCount("unsuspend", ext)-un0, keptAlerts(t)-alerts
	t.Logf("付完续费单：status=%d billing_status=%q 暂停标记=%q，上游解除暂停 %d 次，提醒 %v 次", st, bs, f.suspCode(si), un, n)
	if st != repo.ServiceInstanceStatusSuspended || un != 0 {
		t.Errorf("老暂停到期后再付续费单，不应自动解封：status=%d 上游解除暂停 %d 次", st, un)
	}
	if bs != "normal" {
		t.Errorf("欠费是这台到期没续上引起的，续上了应清，得到 %q", bs)
	}
	if n != 1 {
		t.Errorf("没自动解封的老暂停应发 1 次提醒要人工核对，实际 %v 次", n)
	}
}

// R3-3：同一台老暂停到期以后，自动续费扣上（autoRenewWriteTx 的已过期分支）：同样不解封、要发提醒。
func TestAutoRenewLegacyUnmarkedSuspendExpiredNotResumed(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, _ := f.legacySuspended("r33a")
	runBillingCycleCheck(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(si); st != repo.ServiceInstanceStatusExpired {
		t.Fatalf("前置不成立：应被标成已过期，得到 status=%d", st)
	}
	f.exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
	var exp time.Time
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT expires_at FROM service_instances WHERE id = $1`, si).Scan(&exp)
	newExp := exp.AddDate(0, 1, 0)
	var out autoRenewOutcome
	if err := withTx(f.ctx, func(tx pgx.Tx) error {
		var err error
		out, err = autoRenewWriteTx(f.ctx, tx, si, f.tenant, exp, newExp, exp, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	st, bs, _ := f.state(si)
	t.Logf("自动续费扣上：status=%d billing_status=%q 解封=%v 要提醒=%v", st, bs, out.resumed, out.legacyKept)
	if st != repo.ServiceInstanceStatusSuspended || out.resumed || !out.legacyKept {
		t.Errorf("老暂停到期后自动续费扣上，不应解封、应提醒：status=%d 解封=%v 要提醒=%v", st, out.resumed, out.legacyKept)
	}
}

// otherSuspended 一台 days 天前因别的原因（管理员 / 流量）暂停、开着自动续费、刚到期的机器。
func (f *overdueRenewFix) otherSuspended(name, code string, days int) (int64, string) {
	si, ext := f.inst(name, time.Now().Add(-time.Hour).Truncate(time.Second))
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - make_interval(days => $4),
	        extra = jsonb_build_object($2::text, $3::jsonb) WHERE id = $1`,
		si, suspendreason.ExtraKey, suspendreason.JSON(code, ""), days)
	return si, ext
}

// R3-4：管理员 / 流量暂停了 10 天的机器，今天自动续费扣不上标了欠费；明天 06:00 欠费检查不应按暂停时间算保留期把它终止。
func TestOverdueRetainCountsFromOverdueNotOtherSuspend(t *testing.T) {
	f := newOverdueRenewFix(t)
	adm, admExt := f.otherSuspended("r34adm", suspendreason.CodeAdmin, 10)
	trf, trfExt := f.otherSuspended("r34trf", suspendreason.CodeTraffic, 10)
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 余额 0：扣不上 → 欠费（刚刚）
	for _, si := range []int64{adm, trf} {
		if st, bs, _ := f.state(si); st != repo.ServiceInstanceStatusSuspended || bs != "overdue" {
			t.Fatalf("前置不成立：si=%d 应是已暂停 + 欠费，得到 status=%d %q", si, st, bs)
		}
	}
	t0a, t0t := renewFakeCount("terminate", admExt), renewFakeCount("terminate", trfExt)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	for _, c := range []struct {
		si    int64
		ext   string
		t0    int
		label string
	}{{adm, admExt, t0a, "管理员暂停"}, {trf, trfExt, t0t, "流量暂停"}} {
		st, bs, _ := f.state(c.si)
		term := renewFakeCount("terminate", c.ext) - c.t0
		t.Logf("%s的机器刚欠费、06:00 欠费检查：status=%d billing_status=%q，上游退订 %d 次", c.label, st, bs, term)
		if st == repo.ServiceInstanceStatusTerminated || term > 0 {
			t.Errorf("%s 10 天、刚欠费的机器被当场终止（按暂停时间算了保留期）：status=%d 上游退订 %d 次", c.label, st, term)
		}
	}

	// 口径：别的原因暂停的，从标欠费那一刻起先算宽限期（3 天）再算保留期（7 天），满了照样终止
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_since}', to_jsonb(NOW() - interval '11 days')) WHERE id = $1`, adm)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(adm); st != repo.ServiceInstanceStatusTerminated {
		t.Errorf("管理员暂停、欠费已满「宽限 + 保留」的机器应终止，得到 status=%d", st)
	}
}

// R3-4（和正常机器一样长）：别的原因暂停的机器欠费后，从标欠费那一刻起先算宽限期、再算保留期，
// 「宽限 + 保留」（3 + 7 天）满了才终止；没有暂停标记的老暂停取「暂停时间」「标欠费时间 + 宽限期」里晚的那个。
func TestOverdueRetainOtherSuspendAddsGrace(t *testing.T) {
	f := newOverdueRenewFix(t)
	mk := func(name, code string, suspendedDays, overdueDays int) int64 {
		t.Helper()
		si, _ := f.inst(name, time.Now().Add(240*time.Hour))
		f.exec(`UPDATE service_instances SET status = 2, billing_status = 'overdue', suspended_at = NOW() - make_interval(days => $2::int),
		        extra = jsonb_build_object('overdue_since', to_jsonb(NOW() - make_interval(days => $3::int)),
		                                   'overdue_causes', '{"invoice": true}'::jsonb) WHERE id = $1`,
			si, suspendedDays, overdueDays)
		if code != "" { // 没有标记的老暂停不写暂停标记
			f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, ARRAY[$2::text], $3::jsonb) WHERE id = $1`,
				si, suspendreason.ExtraKey, suspendreason.JSON(code, ""))
		}
		return si
	}
	cases := []struct {
		label string
		si    int64
		term  bool
	}{
		{"管理员暂停 30 天、欠费 8 天（过了保留期、没过宽限 + 保留）", mk("r34g-adm8", suspendreason.CodeAdmin, 30, 8), false},
		{"管理员暂停 30 天、欠费 11 天（过了宽限 + 保留）", mk("r34g-adm11", suspendreason.CodeAdmin, 30, 11), true},
		{"流量暂停 30 天、欠费 9 天", mk("r34g-trf9", suspendreason.CodeTraffic, 30, 9), false},
		{"没有标记的老暂停 30 天、欠费 8 天", mk("r34g-leg8", "", 30, 8), false},
		{"没有标记的老暂停 30 天、欠费 11 天", mk("r34g-leg11", "", 30, 11), true},
		{"没有标记的老欠费暂停（欠费 11 天、宽限后暂停 8 天）", mk("r34g-legod", "", 8, 11), true},
		{"没有标记的老欠费暂停（欠费 9 天、宽限后暂停 6 天）", mk("r34g-legod6", "", 6, 9), false},
	}
	runOverdueCheck(f.ctx, overdueRenewCfg)
	for _, c := range cases {
		st, _, _ := f.state(c.si)
		if got := st == repo.ServiceInstanceStatusTerminated; got != c.term {
			t.Errorf("%s：应终止=%v，得到 status=%d", c.label, c.term, st)
		}
	}
}

// R3-4：欠费暂停的机器照旧从欠费暂停那一刻算保留期（满了终止、没满不动）。
func TestOverdueRetainOverdueSuspendUnchanged(t *testing.T) {
	f := newOverdueRenewFix(t)
	old, _ := f.inst("r34old", time.Now().Add(240*time.Hour))
	fresh, _ := f.inst("r34new", time.Now().Add(240*time.Hour))
	for si, days := range map[int64]int{old: 8, fresh: 2} {
		f.exec(`UPDATE service_instances SET status = 2, billing_status = 'grace_period', suspended_at = NOW() - make_interval(days => $4),
		        extra = jsonb_build_object($2::text, $3::jsonb, 'overdue_since', to_jsonb(NOW() - make_interval(days => $4 + 3)),
		                                   'overdue_causes', '{"invoice": true}'::jsonb) WHERE id = $1`,
			si, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeOverdue, ""), days)
	}
	runOverdueCheck(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(old); st != repo.ServiceInstanceStatusTerminated {
		t.Errorf("欠费暂停满保留期的应终止，得到 status=%d", st)
	}
	if st, _, _ := f.state(fresh); st != repo.ServiceInstanceStatusSuspended {
		t.Errorf("欠费暂停没满保留期的不应终止，得到 status=%d", st)
	}
}

// R3-4：管理员暂停期间到期、欠费（账单逾期引起的，早就欠着）没清的机器，客户付了续费单回到已暂停：
// 不能因为暂停时间、欠费时间都早就过了保留期，第二天就被终止。保留期从回到已暂停那一刻算。
func TestRenewAdminSuspendedExpiredOverdueNotTerminated(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, ext := f.inst("r34exp", time.Now().Add(-time.Hour).Truncate(time.Second))
	f.invoice(2, time.Now().Add(-11*24*time.Hour), si)
	f.exec(`UPDATE service_instances SET status = 2, auto_renew = false, suspended_at = NOW() - interval '12 days', billing_status = 'overdue',
	        extra = jsonb_build_object($2::text, $3::jsonb, 'overdue_since', to_jsonb(NOW() - interval '10 days'),
	                                   'overdue_causes', '{"invoice": true}'::jsonb) WHERE id = $1`,
		si, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, ""))
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 到期 → 已过期，管理员标记留着
	if st, _, _ := f.state(si); st != repo.ServiceInstanceStatusExpired || f.suspCode(si) != suspendreason.CodeAdmin {
		t.Fatalf("前置不成立：应是已过期、留着管理员标记，得到 status=%d 标记=%q", st, f.suspCode(si))
	}
	f.pay(si)
	st, bs, _ := f.state(si)
	t.Logf("付完续费单：status=%d billing_status=%q 标记=%q", st, bs, f.suspCode(si))
	if st != repo.ServiceInstanceStatusSuspended || bs != "overdue" {
		t.Fatalf("前置不成立：应回到已暂停、欠费没清（账单还欠着），得到 status=%d %q", st, bs)
	}
	t0 := renewFakeCount("terminate", ext)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	st2, _, _ := f.state(si)
	term := renewFakeCount("terminate", ext) - t0
	t.Logf("付完续费单后的 06:00 欠费检查：status=%d，上游退订 %d 次", st2, term)
	if st2 == repo.ServiceInstanceStatusTerminated || term > 0 {
		t.Errorf("付了续费单的机器反而被终止了：status=%d 上游退订 %d 次（过期期间不进第 3 步，付完回到已暂停就按老时间算了保留期）", st2, term)
	}
}
