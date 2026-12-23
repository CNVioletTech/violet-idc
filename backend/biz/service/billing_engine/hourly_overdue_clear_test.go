package billing_engine

// 按小时计费（后付费 + hourly）欠费以后，钱补上了欠费要清（exec-10）。
//
// 有一小时没扣上会标欠费；客户充值以后每小时都扣上了，以前欠费却一直不清，宽限期满照样停机、保留期满终止删机，
// 停机以后再充值也没有任何入口能恢复。现在：
//   - 运行中的：补扣到追平现在为止才清；只补上一部分的不清（真欠费照样停机）；
//   - 欠费停机的：停机以前用掉的小时余额够付、再加够一小时的，扣掉这部分、恢复运行；停机那几天不收钱；
//   - 管理员点「恢复」：租户没有逾期账单、这台也没到期的，欠费一起清；否则回包写明还会再停。
// 不直接改状态：时间一天一天往前推（把各个时间戳整体前移一天），每天按真实顺序跑一遍计费任务。
// 需要真实 PostgreSQL，渠道用 lifecycle_autorenew_test.go 的 renewFake 计数。

import (
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shopspring/decimal"
)

// hourly 一台每小时 1 元的后付费机器，next 是下一次该扣的时刻。
func (f *overdueRenewFix) hourly(name string, next time.Time) (int64, string) {
	f.t.Helper()
	id := f.one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
	                   billing_status, current_price, extra, purchased_at, next_billing_at)
		VALUES ($1, $2, $3, '{}'::jsonb, 1, 'postpaid', 'hourly', 'normal', 1, '{}'::jsonb, NOW() - interval '30 days', $4) RETURNING id`,
		f.tenant, f.pid, name, next)
	ext := "ovh-" + name + "-" + f.sfx
	f.exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, 0, $3, 'active')`, id, renewFakeName, ext)
	return id, ext
}

func (f *overdueRenewFix) setBalance(v string) {
	f.t.Helper()
	f.exec(`UPDATE asset_accounts SET balance = $2::numeric WHERE id = $1`, f.acct, v)
}

func (f *overdueRenewFix) balance() decimal.Decimal {
	f.t.Helper()
	var s string
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT balance::text FROM asset_accounts WHERE id = $1`, f.acct).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return decimal.RequireFromString(s)
}

func (f *overdueRenewFix) nextBilling(id int64) time.Time {
	f.t.Helper()
	var ts time.Time
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT next_billing_at FROM service_instances WHERE id = $1`, id).Scan(&ts); err != nil {
		f.t.Fatal(err)
	}
	return ts
}

// advance 时间往前走 d：这一台的各个时间戳整体前移。
func (f *overdueRenewFix) advance(id int64, d time.Duration) {
	f.t.Helper()
	f.exec(`UPDATE service_instances SET
		next_billing_at = next_billing_at - $2::interval,
		suspended_at = suspended_at - $2::interval,
		extra = CASE WHEN extra ? 'overdue_since'
		             THEN jsonb_set(extra, '{overdue_since}', to_jsonb((extra->>'overdue_since')::timestamptz - $2::interval))
		             ELSE extra END
		WHERE id = $1`, id, d)
}

// day 过一天：01:00 出账、02:00 自动扣款、计费周期流转、小时计费（一次补齐 24 小时）、06:00 欠费检查。
func (f *overdueRenewFix) day(id int64) {
	f.t.Helper()
	f.advance(id, 24*time.Hour)
	runInvoiceGeneration(f.ctx, overdueRenewCfg)
	runInvoiceAutoPay(f.ctx, overdueRenewCfg)
	runBillingCycleCheck(f.ctx, overdueRenewCfg)
	runHourlyBilling(f.ctx, overdueRenewCfg)
	runOverdueCheck(f.ctx, overdueRenewCfg)
}

// arrearsSuspended 走真实流程造一台「余额为 0、宽限期满被欠费停机」的按小时机器。
func (f *overdueRenewFix) arrearsSuspended(name string) (int64, string) {
	f.t.Helper()
	id, ext := f.hourly(name, time.Now().Add(-10*time.Minute))
	runHourlyBilling(f.ctx, overdueRenewCfg)
	for d := 0; d < 4; d++ {
		f.day(id)
	}
	if st, bs, _ := f.state(id); st != repo.ServiceInstanceStatusSuspended || bs != "grace_period" || f.suspCode(id) != suspendreason.CodeOverdue {
		f.t.Fatalf("前置不成立：余额一直是 0，第 4 天应已欠费停机，得到 status=%d %q 标记=%q", st, bs, f.suspCode(id))
	}
	return id, ext
}

// owedHours 停机以前用掉、没扣上的小时数。
func (f *overdueRenewFix) owedHours(id int64) int64 {
	f.t.Helper()
	return f.one(`SELECT CEIL(EXTRACT(EPOCH FROM (suspended_at - next_billing_at)) / 3600)::bigint FROM service_instances WHERE id = $1`, id)
}

// 对照：余额一直够的，两周里一直运行，每小时扣 1 元，一分不多一分不少。
func TestHourlyAlwaysPaidStaysRunning(t *testing.T) {
	f := newOverdueRenewFix(t)
	f.setBalance("1000")
	id, ext := f.hourly("ok", time.Now().Add(-10*time.Minute))
	runHourlyBilling(f.ctx, overdueRenewCfg)
	for d := 0; d < 14; d++ {
		f.day(id)
	}
	st, bs, _ := f.state(id)
	t.Logf("第 14 天：status=%d %s 余额=%s 上游暂停 %d 次", st, bs, f.balance(), renewFakeCount("suspend", ext))
	if st != repo.ServiceInstanceStatusActive || bs != "normal" || renewFakeCount("suspend", ext) != 0 {
		t.Fatalf("余额一直够的机器不该停：status=%d %s", st, bs)
	}
	if want := decimal.NewFromInt(1000 - 1 - 14*24); !f.balance().Equal(want) {
		t.Fatalf("应扣 %d 小时，余额应是 %s，实际 %s", 1+14*24, want, f.balance())
	}
}

// 对照：真欠费的（一直不充值）照样宽限期满停机、保留期满终止。
func TestHourlyRealArrearsStillSuspendedAndTerminated(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, ext := f.arrearsSuspended("arrears")
	if renewFakeCount("suspend", ext) != 1 {
		t.Errorf("欠费停机上游应暂停 1 次，实际 %d 次", renewFakeCount("suspend", ext))
	}
	for d := 0; d < 9; d++ {
		f.day(id)
	}
	st, _, _ := f.state(id)
	if st != repo.ServiceInstanceStatusTerminated || renewFakeCount("terminate", ext) != 1 {
		t.Fatalf("一直不充值的，保留期满应终止并去上游退订：status=%d 退订 %d 次", st, renewFakeCount("terminate", ext))
	}
}

// 只有一小时没扣上、当天就充值：补扣追平以后欠费清掉，之后两周都不停机。
func TestHourlyOverdueClearedAfterCatchUp(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, ext := f.hourly("miss", time.Now().Add(-10*time.Minute))
	runHourlyBilling(f.ctx, overdueRenewCfg) // 余额 0：扣不上，标欠费
	if _, bs, _ := f.state(id); bs != "overdue" {
		t.Fatalf("前置不成立：余额 0 应标欠费，得到 %q", bs)
	}
	f.setBalance("1000")
	runHourlyBilling(f.ctx, overdueRenewCfg) // 补扣上了
	if _, bs, _ := f.state(id); bs != "normal" || f.causes(id) != "" {
		t.Errorf("补扣追平以后欠费应清掉，得到 %q 起因=%s", bs, f.causes(id))
	}
	for d := 1; d <= 14; d++ {
		f.day(id)
		if st, bs, _ := f.state(id); st != repo.ServiceInstanceStatusActive {
			t.Fatalf("账上还有 %s 元、每小时都在扣，第 %d 天却 status=%d %s（上游暂停 %d 次、退订 %d 次）",
				f.balance(), d, st, bs, renewFakeCount("suspend", ext), renewFakeCount("terminate", ext))
		}
	}
}

// 只补上一部分的不清：一轮最多补 72 小时，欠 100 小时的第一轮还没追平，第二轮追平了才清；
// 钱只够补一部分的，欠费和欠费起点都不动，宽限期满照样停机。
func TestHourlyPartialCatchUpKeepsOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	since := time.Now().Add(-100 * time.Hour)
	mark := func(id int64) {
		f.exec(`UPDATE service_instances SET billing_status = 'overdue',
			extra = jsonb_build_object('overdue_since', $2::timestamptz, 'overdue_causes', '{"usage": true}'::jsonb) WHERE id = $1`, id, since)
	}
	id, _ := f.hourly("part", since.Add(30*time.Minute))
	mark(id)
	f.setBalance("1000")
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if _, bs, _ := f.state(id); bs != "overdue" {
		t.Errorf("一轮只补 72 小时、还差着的，不应清欠费，得到 %q（下一次该扣 %s）", bs, f.nextBilling(id).Format("01-02 15:04"))
	}
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if _, bs, _ := f.state(id); bs != "normal" {
		t.Errorf("第二轮追平了，欠费应清掉，得到 %q", bs)
	}

	f.setBalance("10")
	poor, _ := f.hourly("poor", since.Add(30*time.Minute))
	mark(poor)
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if _, bs, _ := f.state(poor); bs != "overdue" {
		t.Errorf("钱只够补 10 小时的，不应清欠费，得到 %q", bs)
	}
	runOverdueCheck(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(poor); st != repo.ServiceInstanceStatusSuspended {
		t.Errorf("真欠费、宽限期满的照样要停机，得到 status=%d", st)
	}
}

// 欠费停机以后充值：停机以前用掉的小时补扣上、恢复运行、上游解除暂停一次；停机那几天不收钱。
func TestHourlySuspendedResumesAfterTopUp(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, ext := f.arrearsSuspended("topup")
	f.advance(id, 5*24*time.Hour) // 又停了 5 天
	owed := f.owedHours(id)
	f.setBalance("1000")
	runHourlyBilling(f.ctx, overdueRenewCfg)
	st, bs, _ := f.state(id)
	paid := decimal.NewFromInt(1000).Sub(f.balance())
	t.Logf("充值后：status=%d %s 停机前欠 %d 小时，扣了 %s 元，下一次该扣 %s", st, bs, owed, paid, f.nextBilling(id).Format("01-02 15:04"))
	if st != repo.ServiceInstanceStatusActive || bs != "normal" || f.suspCode(id) != "" {
		t.Fatalf("充值以后应恢复运行、清欠费：status=%d %q 标记=%q", st, bs, f.suspCode(id))
	}
	if renewFakeCount("unsuspend", ext) != 1 {
		t.Errorf("上游应解除暂停 1 次，实际 %d 次", renewFakeCount("unsuspend", ext))
	}
	// 恢复以后再跑两轮：最多再收恢复以后的第 1 个小时
	runHourlyBilling(f.ctx, overdueRenewCfg)
	runHourlyBilling(f.ctx, overdueRenewCfg)
	total := decimal.NewFromInt(1000).Sub(f.balance())
	if total.LessThan(decimal.NewFromInt(owed)) || total.GreaterThan(decimal.NewFromInt(owed+1)) {
		t.Errorf("应只收停机前欠的 %d 小时（加恢复后的 1 小时），实际收了 %s 元：停机那 5 天不该收", owed, total)
	}
	for d := 0; d < 10; d++ {
		f.day(id)
	}
	if st, bs, _ := f.state(id); st != repo.ServiceInstanceStatusActive || bs != "normal" {
		t.Errorf("恢复以后余额一直够，不该再停：status=%d %q", st, bs)
	}
}

// 每分钟的计费周期流转也会接上：充值以后不用等到下一个整点。
func TestHourlySuspendedResumesOnMinuteTick(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, _ := f.arrearsSuspended("tick")
	f.setBalance("1000")
	runBillingCycleCheck(f.ctx, overdueRenewCfg)
	if st, bs, _ := f.state(id); st != repo.ServiceInstanceStatusActive || bs != "normal" {
		t.Fatalf("充值后一分钟内应恢复：status=%d %q", st, bs)
	}
}

// 充的钱不够付停机前欠的：一分不扣、照旧停着，补够了才恢复。
func TestHourlySuspendedNotEnoughBalance(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, ext := f.arrearsSuspended("short")
	owed := f.owedHours(id)
	f.setBalance(decimal.NewFromInt(owed).String()) // 正好够欠的、不够再跑一小时
	runHourlyBilling(f.ctx, overdueRenewCfg)
	runBillingCycleCheck(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(id); st != repo.ServiceInstanceStatusSuspended || !f.balance().Equal(decimal.NewFromInt(owed)) || renewFakeCount("unsuspend", ext) != 0 {
		t.Fatalf("钱不够时应照旧停着、一分不扣：status=%d 余额=%s", st, f.balance())
	}
	f.setBalance(decimal.NewFromInt(owed + 1).String())
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("补够了应恢复：status=%d", st)
	}
}

// 租户还有没付的账单：小时补扣上了也先不恢复（和付清账单恢复同一个前提）；账单付清以后恢复，停机那几天不补扣。
func TestHourlySuspendedWaitsForUnpaidInvoice(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, _ := f.arrearsSuspended("inv")
	f.advance(id, 2*24*time.Hour)
	owed := f.owedHours(id)
	inv := f.invoice(2, time.Now().Add(-24*time.Hour), 0)
	f.setBalance("1000")
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(id); st != repo.ServiceInstanceStatusSuspended {
		t.Fatalf("租户还有逾期账单，不应恢复：status=%d", st)
	}
	f.exec(`UPDATE invoices SET status = 1 WHERE id = $1`, inv)
	RestoreTenantInstances(f.ctx, f.tenant)
	if st, bs, _ := f.state(id); st != repo.ServiceInstanceStatusActive || bs != "normal" {
		t.Fatalf("账单付清以后应恢复：status=%d %q", st, bs)
	}
	runHourlyBilling(f.ctx, overdueRenewCfg)
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if total := decimal.NewFromInt(1000).Sub(f.balance()); total.GreaterThan(decimal.NewFromInt(owed + 1)) {
		t.Errorf("停机前欠 %d 小时，实际收了 %s 元：停机期间不该收", owed, total)
	}
}

// 付清账单先恢复了、停机前的小时还没补扣：欠的小时照样要收（不多不少），不因为恢复就免掉。
func TestHourlyResumeKeepsOwedHours(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, _ := f.arrearsSuspended("keep")
	f.advance(id, 3*24*time.Hour)
	owed := f.owedHours(id)
	RestoreTenantInstances(f.ctx, f.tenant)
	if st, _, _ := f.state(id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("前置不成立：付清账单应恢复，status=%d", st)
	}
	f.setBalance("1000")
	for i := 0; i < 3; i++ {
		runHourlyBilling(f.ctx, overdueRenewCfg)
	}
	total := decimal.NewFromInt(1000).Sub(f.balance())
	if total.LessThan(decimal.NewFromInt(owed)) || total.GreaterThan(decimal.NewFromInt(owed+1)) {
		t.Errorf("停机前欠 %d 小时，应收 %d～%d 元，实际 %s 元", owed, owed, owed+1, total)
	}
}

// 管理员因违规停的按小时机器，欠费补上了：欠费清掉，照旧停着、不去上游解除暂停；也不会因为「欠费」被终止。
func TestHourlyAdminSuspendedDebtClearedStaysSuspended(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, ext := f.hourly("admin", time.Now().Add(-10*time.Minute))
	runHourlyBilling(f.ctx, overdueRenewCfg)
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW(), extra = extra || jsonb_build_object($2::text, $3::jsonb) WHERE id = $1`,
		id, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, "违规"))
	f.setBalance("1000")
	for d := 0; d < 14; d++ {
		f.day(id)
	}
	st, bs, _ := f.state(id)
	if st != repo.ServiceInstanceStatusSuspended || bs != "normal" || f.suspCode(id) != suspendreason.CodeAdmin || renewFakeCount("unsuspend", ext) != 0 {
		t.Fatalf("应照旧是管理员暂停、欠费已清：status=%d %q 标记=%q 解除暂停 %d 次", st, bs, f.suspCode(id), renewFakeCount("unsuspend", ext))
	}
}

// 整点的小时计费和每分钟的补扣撞在一起：同一个小时只扣一次。
func TestHourlyConcurrentRunsChargeOnce(t *testing.T) {
	f := newOverdueRenewFix(t)
	since := time.Now().Add(-40*time.Hour - 30*time.Minute)
	id, _ := f.hourly("race", since)
	f.exec(`UPDATE service_instances SET billing_status = 'overdue',
		extra = jsonb_build_object('overdue_since', NOW(), 'overdue_causes', '{"usage": true}'::jsonb) WHERE id = $1`, id)
	f.setBalance("1000")
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				runHourlyBilling(f.ctx, overdueRenewCfg)
			} else {
				runBillingCycleCheck(f.ctx, overdueRenewCfg)
			}
		}(i)
	}
	wg.Wait()
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if total := decimal.NewFromInt(1000).Sub(f.balance()); !total.Equal(decimal.NewFromInt(41)) {
		t.Errorf("41 个小时应扣 41 元，实际 %s 元", total)
	}
	if _, bs, _ := f.state(id); bs != "normal" {
		t.Errorf("追平以后欠费应清掉，得到 %q", bs)
	}
}

// ---- 管理员点「恢复」----

func (f *overdueRenewFix) adminUnsuspend(id int64) *service_instance_service.SyncNoticeSlot {
	f.t.Helper()
	c := app.NewContext(0)
	c.Set("admin_id", int64(1))
	ctx, slot := service_instance_service.WithSyncNotice(f.ctx)
	if _, rc := service_instance_service.Get().AdminUnsuspendServiceInstance(ctx, c, &service_instance.AdminActionServiceInstanceReq{Id: id}); rc != code.Success {
		f.t.Fatalf("恢复失败 code=%d", rc)
	}
	return slot
}

// 按小时的欠费停机，管理员点「恢复」：欠费一起清，停机那几天不收钱，第二天不会又被停。
func TestAdminUnsuspendClearsHourlyOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, ext := f.arrearsSuspended("adm")
	f.advance(id, 5*24*time.Hour)
	owed := f.owedHours(id)
	slot := f.adminUnsuspend(id)
	if st, bs, _ := f.state(id); st != repo.ServiceInstanceStatusActive || bs != "normal" || slot.OverdueKept() != "" {
		t.Fatalf("恢复以后应是运行中、欠费已清：status=%d %q 提示=%q", st, bs, slot.OverdueKept())
	}
	if renewFakeCount("unsuspend", ext) != 1 {
		t.Errorf("上游应解除暂停 1 次，实际 %d 次", renewFakeCount("unsuspend", ext))
	}
	f.setBalance("1000")
	f.day(id)
	if st, _, _ := f.state(id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("管理员恢复以后第二天又被当欠费停机：status=%d", st)
	}
	runHourlyBilling(f.ctx, overdueRenewCfg)
	if total := decimal.NewFromInt(1000).Sub(f.balance()); total.GreaterThan(decimal.NewFromInt(owed + 25)) {
		t.Errorf("停机前欠 %d 小时、恢复后又跑了 24 小时，最多收 %d 元，实际 %s 元", owed, owed+25, total)
	}
	for d := 0; d < 10; d++ {
		f.day(id)
	}
	if st, bs, _ := f.state(id); st != repo.ServiceInstanceStatusActive || bs != "normal" {
		t.Errorf("余额一直够，不该再停：status=%d %q", st, bs)
	}
}

// 管理员恢复了、客户还是没充值：重新给一个宽限期，到点照样停。
func TestAdminUnsuspendHourlyStillBrokeSuspendsAgain(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, _ := f.arrearsSuspended("broke")
	f.adminUnsuspend(id)
	f.day(id)
	if st, _, _ := f.state(id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("恢复以后应重新给宽限期，第二天就停了：status=%d", st)
	}
	for d := 0; d < 4; d++ {
		f.day(id)
	}
	if st, _, _ := f.state(id); st != repo.ServiceInstanceStatusSuspended {
		t.Errorf("一直没充值，新的宽限期满应再停：status=%d", st)
	}
}

// 预付费机器因租户账单逾期停的：账单还逾期着，管理员恢复以后欠费照旧，回包写明还会再停；账单付清了再恢复的一起清。
func TestAdminUnsuspendTellsWhenOverdueInvoiceRemains(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, _ := f.inst("adminv", time.Now().Add(20*24*time.Hour).Truncate(time.Second))
	suspend := func() {
		f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - interval '1 day', billing_status = 'grace_period', auto_renew = false,
			extra = jsonb_build_object($2::text, $3::jsonb, 'overdue_since', to_jsonb(NOW() - interval '4 days'), 'overdue_causes', '{"invoice": true}'::jsonb)
			WHERE id = $1`, si, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeOverdue, ""))
	}
	inv := f.invoice(2, time.Now().Add(-5*24*time.Hour), si)
	suspend()
	slot := f.adminUnsuspend(si)
	st, bs, _ := f.state(si)
	if st != repo.ServiceInstanceStatusActive || bs == "normal" || slot.OverdueKept() != "invoice" {
		t.Errorf("账单还逾期着：应恢复运行、欠费照旧、回包提示 invoice，得到 status=%d %q 提示=%q", st, bs, slot.OverdueKept())
	}
	runOverdueCheck(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(si); st != repo.ServiceInstanceStatusSuspended {
		t.Errorf("提示说还会再停，下一次欠费检查应再停：status=%d", st)
	}

	f.exec(`UPDATE invoices SET status = 1 WHERE id = $1`, inv)
	suspend()
	slot = f.adminUnsuspend(si)
	if _, bs, _ := f.state(si); bs != "normal" || slot.OverdueKept() != "" {
		t.Errorf("没有逾期账单了，管理员恢复应一起清欠费：%q 提示=%q", bs, slot.OverdueKept())
	}
	runOverdueCheck(f.ctx, overdueRenewCfg)
	if st, _, _ := f.state(si); st != repo.ServiceInstanceStatusActive {
		t.Errorf("清了欠费第二天不该再停：status=%d", st)
	}
}

// 预付费机器自己到期没续上停的：管理员恢复以后欠费照旧，回包写明还没续费、还会再停。
func TestAdminUnsuspendTellsWhenExpired(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, _ := f.inst("admexp", time.Now().Add(-5*24*time.Hour).Truncate(time.Second))
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - interval '1 day', billing_status = 'grace_period',
		extra = jsonb_build_object($2::text, $3::jsonb, 'overdue_since', to_jsonb(NOW() - interval '4 days'), 'overdue_causes', '{"renew": true}'::jsonb)
		WHERE id = $1`, si, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeOverdue, ""))
	slot := f.adminUnsuspend(si)
	if st, bs, _ := f.state(si); st != repo.ServiceInstanceStatusActive || bs == "normal" || slot.OverdueKept() != "expired" {
		t.Errorf("到期没续上的：应恢复运行、欠费照旧、回包提示 expired，得到 status=%d %q 提示=%q", st, bs, slot.OverdueKept())
	}
}

// 没有管理员身份的调用（下游面板发来的解除暂停）不清欠费，和以前一样。
func TestUnsuspendWithoutAdminKeepsOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	id, _ := f.arrearsSuspended("down")
	if _, rc := service_instance_service.Get().AdminUnsuspendServiceInstance(f.ctx, app.NewContext(0), &service_instance.AdminActionServiceInstanceReq{Id: id}); rc != code.Success {
		t.Fatalf("恢复失败 code=%d", rc)
	}
	if _, bs, _ := f.state(id); bs == "normal" {
		t.Errorf("不是管理员点的恢复，不应清欠费")
	}
}
