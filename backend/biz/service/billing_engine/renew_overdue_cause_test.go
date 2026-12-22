package billing_engine

// 付了钱以后欠费清不清、暂停解不解，要和欠费的起因、暂停的原因对上（2.6.3.1 第二轮复核 R2a、R2c、R2d、R2j）。
//
//   R2a 管理员暂停（违规 / 风控）的机器同时欠了费：客户充值后自动续费扣款成功、或者付清账单，以前都会把它解封。
//       现在和客户续费单（A1）同一套判断：只解欠费引起的暂停（暂停标记是欠费）。
//   R2c 欠费是租户的逾期账单引起的（overdue_check 第 1 步）：客户只付了这台的续费单，以前清欠费、恢复运行，账单还欠着，
//       之后也不会再因为这张账单被催收。现在续费只延到期日，不清欠费、不解封，付清账单才恢复。
//       这台到期没续上引起的照样清；租户还有和这台有关的逾期账单的不清；升级前标的欠费没记起因，排除不了账单 / 用量的
//       也不清、发提醒。付清账单也只清账单、用量引起的：这台自己到期没续上的，要续上才清。
//   R2d 自动续费扣款排队的时候，06:00 的欠费检查把它暂停、当场停了上游；扣款成功以后要按写库那一刻的真实状态
//       决定去不去上游解除暂停（以前按扣款前重读的「运行中」判断，不发：本地运行中、上游停着、钱扣了）。
//   R2j 没有暂停标记的老暂停（2.6.0.0 以前停的，也可能是流量超额停的）：续费清了欠费也不自动解封，发提醒要人工核对。
// 需要真实 PostgreSQL。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/prometheus/client_golang/prometheus"
)

// renewKeptScenario 付了钱、欠费没清或暂停没自动解除、要人工核对的提醒场景（pkg/alert）。
const renewKeptScenario = "renew_overdue_kept"

func (f *overdueRenewFix) suspCode(id int64) string {
	var c string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(extra->'suspension'->>'code', '') FROM service_instances WHERE id = $1`, id).Scan(&c)
	return c
}

func (f *overdueRenewFix) causes(id int64) string {
	var c string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE((extra->'overdue_causes')::text, '') FROM service_instances WHERE id = $1`, id).Scan(&c)
	return c
}

// invoice 给租户开一张账单（status：0 待付 / 2 逾期），明细关联到 items 里的实例（0 = 不关联实例）。
func (f *overdueRenewFix) invoice(status int, due time.Time, items ...int64) int64 {
	f.t.Helper()
	id := f.one(`INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end,
	                total_amount, paid_amount, adjustment_amount, subtotal, tax_amount,
	                status, invoice_type, currency, due_at, created_at, updated_at)
	              VALUES ($1, $2, NOW() - interval '40 days', NOW() - interval '10 days', 50, 0, 0, 50, 0,
	                      $3, 'periodic', 'CNY', $4, NOW(), NOW()) RETURNING id`,
		f.tenant, fmt.Sprintf("OVRINV%d", time.Now().UnixNano()), status, due)
	for _, si := range items {
		var ref any
		if si > 0 {
			ref = si
		}
		f.exec(`INSERT INTO invoice_items (invoice_id, service_instance_id, description, amount, billing_type, created_at)
		        VALUES ($1, $2, 'ovr', 50, 'one_time', NOW())`, id, ref)
	}
	f.t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM invoice_items WHERE invoice_id = $1`, id)
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM invoices WHERE id = $1`, id)
	})
	return id
}

// keptAlerts 「付了钱、欠费没清 / 暂停没自动解除」提醒发了几次（billing_money_critical_failures_total）。
func keptAlerts(t *testing.T) float64 {
	t.Helper()
	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() != "billing_money_critical_failures_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			for _, lp := range m.GetLabel() {
				if lp.GetName() == "scenario" && lp.GetValue() == renewKeptScenario {
					return m.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}

// R2a：管理员暂停的机器自动续费扣不上进了欠费，客户充值后自动续费扣款成功：清欠费（起因是这台到期没续上），但照旧已暂停、不去上游解除暂停。
func TestAutoRenewKeepsAdminSuspendWhileOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	si, ext := f.inst("r2a", expired)
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - interval '2 days',
	        extra = jsonb_build_object($2::text, $3::jsonb) WHERE id = $1`,
		si, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, ""))
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 余额 0：扣不上 → 标欠费
	if st, bs, _ := f.state(si); st != repo.ServiceInstanceStatusSuspended || bs != "overdue" || f.suspCode(si) != suspendreason.CodeAdmin {
		t.Fatalf("前置不成立：应是管理员暂停 + 欠费，得到 status=%d %q 标记=%q", st, bs, f.suspCode(si))
	}

	// 客户充了值，冷却过了，下一轮自动续费
	f.exec(`UPDATE asset_accounts SET balance = 1000 WHERE id = $1`, f.acct)
	f.exec(`UPDATE service_instances SET extra = extra - 'auto_renew_tried_at' WHERE id = $1`, si)
	un0 := renewFakeCount("unsuspend", ext)
	runBillingCycleCheck(f.ctx, overdueRenewCfg)
	st, bs, exp := f.state(si)
	un := renewFakeCount("unsuspend", ext) - un0
	t.Logf("充值后自动续费：status=%d billing_status=%q 标记=%q 到期 %s，上游解除暂停 %d 次", st, bs, f.suspCode(si), exp.Local().Format("2006-01-02"), un)
	if !exp.After(time.Now()) {
		t.Fatalf("前置不成立：余额够了，自动续费应扣款续上，到期 %s", exp.Local().Format("2006-01-02 15:04"))
	}
	if st != repo.ServiceInstanceStatusSuspended || f.suspCode(si) != suspendreason.CodeAdmin || un != 0 {
		t.Errorf("管理员暂停（违规 / 风控）的机器不应被自动续费解封：status=%d 标记=%q 上游解除暂停 %d 次", st, f.suspCode(si), un)
	}
	if bs != "normal" {
		t.Errorf("欠费是这台到期没续上引起的，续上了应清掉，得到 %q", bs)
	}
}

// R2a：管理员暂停的机器同时欠着账单的费，客户付清了账单：清欠费，但照旧已暂停、不去上游解除暂停。
func TestInvoicePaidKeepsAdminSuspendWhileOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, ext := f.inst("r2a-inv", time.Now().Add(20*24*time.Hour).Truncate(time.Second))
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - interval '2 days', billing_status = 'overdue',
	        extra = jsonb_build_object($2::text, $3::jsonb, 'overdue_since', to_jsonb(NOW() - interval '1 day'),
	                                   'overdue_causes', '{"invoice": true}'::jsonb) WHERE id = $1`,
		si, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, ""))
	un0 := renewFakeCount("unsuspend", ext)
	RestoreTenantInstances(f.ctx, f.tenant) // 租户名下的账单都付清了
	st, bs, _ := f.state(si)
	un := renewFakeCount("unsuspend", ext) - un0
	t.Logf("付清账单以后：status=%d billing_status=%q 标记=%q，上游解除暂停 %d 次", st, bs, f.suspCode(si), un)
	if st != repo.ServiceInstanceStatusSuspended || f.suspCode(si) != suspendreason.CodeAdmin || un != 0 {
		t.Errorf("管理员暂停的机器不应因为付清账单被解封：status=%d 标记=%q 上游解除暂停 %d 次", st, f.suspCode(si), un)
	}
	if bs != "normal" {
		t.Errorf("账单引起的欠费，账单付清了应清掉，得到 %q", bs)
	}
}

// R2c：租户账单逾期、机器因此被欠费暂停；客户只付了这台的续费单：只延到期日，不清欠费、不解封；付清账单才恢复。
func TestRenewKeepsInvoiceCausedOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	far := time.Now().Add(20 * 24 * time.Hour).Truncate(time.Second)
	si, ext := f.inst("r2c-inv", far)
	f.exec(`UPDATE service_instances SET auto_renew = false WHERE id = $1`, si)
	inv := f.invoice(0, time.Now().Add(-24*time.Hour), si)
	runOverdueCheck(f.ctx, overdueRenewCfg) // 账单逾期 → 租户名下运行中的机器标欠费
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_since}', to_jsonb(NOW() - interval '4 days')) WHERE id = $1`, si)
	runOverdueCheck(f.ctx, overdueRenewCfg) // 宽限期满 → 欠费暂停
	if st, bs, _ := f.state(si); st != repo.ServiceInstanceStatusSuspended || bs != "grace_period" {
		t.Fatalf("前置不成立：应因账单逾期被欠费暂停，得到 %d %q", st, bs)
	}

	un0 := renewFakeCount("unsuspend", ext)
	f.pay(si) // 只付了这台的续费单，账单没付
	st, bs, exp := f.state(si)
	t.Logf("只付续费单：status=%d billing_status=%q 起因=%s 到期 %s，上游解除暂停 %d 次", st, bs, f.causes(si),
		exp.Local().Format("2006-01-02"), renewFakeCount("unsuspend", ext)-un0)
	if !exp.After(far) {
		t.Errorf("续费单照样要延到期日，到期 %s", exp.Local().Format("2006-01-02"))
	}
	if st != repo.ServiceInstanceStatusSuspended || (bs != "overdue" && bs != "grace_period") || renewFakeCount("unsuspend", ext) != un0 {
		t.Errorf("账单还逾期着，付续费单不应清欠费、解封：status=%d billing_status=%q", st, bs)
	}
	runOverdueCheck(f.ctx, overdueRenewCfg)
	if st2, _, _ := f.state(si); st2 != repo.ServiceInstanceStatusSuspended {
		t.Errorf("账单还逾期着，催收应照旧：再跑 overdue_check 得到 status=%d", st2)
	}

	// 付清账单：恢复
	f.exec(`UPDATE invoices SET status = 1, paid_amount = total_amount WHERE id = $1`, inv)
	RestoreTenantInstances(f.ctx, f.tenant)
	st, bs, _ = f.state(si)
	t.Logf("付清账单以后：status=%d billing_status=%q，上游解除暂停 %d 次", st, bs, renewFakeCount("unsuspend", ext)-un0)
	if st != repo.ServiceInstanceStatusActive || bs != "normal" || renewFakeCount("unsuspend", ext)-un0 != 1 {
		t.Errorf("付清账单应恢复运行、去上游解除暂停 1 次：status=%d billing_status=%q 解除暂停 %d 次", st, bs, renewFakeCount("unsuspend", ext)-un0)
	}
}

// R2c：到期没续上引起的欠费，付了续费单照样清；但租户还有和这台有关的逾期账单的不清（别的机器的逾期账单不算）。
func TestRenewClearsOwnOverdueUnlessRelatedInvoiceOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	a, _ := f.inst("r2c-a", expired)
	b, _ := f.inst("r2c-b", expired)
	other, _ := f.inst("r2c-o", time.Now().Add(20*24*time.Hour))
	f.exec(`UPDATE service_instances SET auto_renew = false WHERE id = $1`, other)
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 余额 0：a、b 扣不上 → 标欠费（起因：到期没续上）
	for _, id := range []int64{a, b} {
		if _, bs, _ := f.state(id); bs != "overdue" {
			t.Fatalf("前置不成立：si=%d 应已标欠费，得到 %q", id, bs)
		}
	}
	f.invoice(2, time.Now().Add(-48*time.Hour), a)     // 和 a 有关的逾期账单
	f.invoice(2, time.Now().Add(-48*time.Hour), other) // 别的机器的逾期账单

	f.pay(a)
	f.pay(b)
	_, bsA, _ := f.state(a)
	_, bsB, _ := f.state(b)
	t.Logf("付完续费单：a billing_status=%q 起因=%s；b billing_status=%q", bsA, f.causes(a), bsB)
	if bsA == "normal" {
		t.Errorf("租户还有和 a 有关的逾期账单，a 付了续费单不应清欠费")
	}
	if bsB != "normal" {
		t.Errorf("b 的欠费是它自己到期没续上引起的，逾期账单是别的机器的，付了续费单应清掉，得到 %q", bsB)
	}
}

// R2c：这台自己到期没续上引起的欠费，客户付清了别的账单（租户名下没有未付账单了）：不清，要续上才清。
func TestInvoicePaidKeepsRenewCausedOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, _ := f.inst("r2c-r", time.Now().Add(-time.Hour).Truncate(time.Second))
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 扣不上 → 标欠费（起因：到期没续上）
	if _, bs, _ := f.state(si); bs != "overdue" {
		t.Fatalf("前置不成立：应已标欠费，得到 %q", bs)
	}
	RestoreTenantInstances(f.ctx, f.tenant)
	_, bs, exp := f.state(si)
	t.Logf("付清别的账单以后：billing_status=%q 起因=%s 到期 %s", bs, f.causes(si), exp.Local().Format("2006-01-02 15:04"))
	if bs == "normal" {
		t.Errorf("这台到期没续上（到期 %s 还在过去），付清别的账单不应清它的欠费", exp.Local().Format("2006-01-02 15:04"))
	}
}

// R2c：升级前标的欠费没记起因。租户名下没有任何没付的账单、这台也没有没扣的用量：只可能是到期没续上，付了续费单清掉；
// 租户还有没付的账单：分不清，不清、发提醒要人工核对。
func TestRenewLegacyOverdueWithoutCause(t *testing.T) {
	f := newOverdueRenewFix(t)
	far := time.Now().Add(-time.Hour).Truncate(time.Second)
	a, _ := f.inst("r2c-la", far)
	b, _ := f.inst("r2c-lb", far)
	f.exec(`UPDATE service_instances SET auto_renew = false, billing_status = 'overdue',
	        extra = jsonb_build_object('overdue_since', to_jsonb(NOW() - interval '1 day')) WHERE id = ANY($1)`, []int64{a, b})

	f.pay(a)
	_, bsA, _ := f.state(a)
	f.invoice(0, time.Now().Add(5*24*time.Hour), 0) // 租户有一张还没到期的账单（不关联实例）
	alerts := keptAlerts(t)
	f.pay(b)
	_, bsB, _ := f.state(b)
	n := keptAlerts(t) - alerts
	t.Logf("老欠费：a（租户没有没付的账单）billing_status=%q；b（租户有没付的账单）billing_status=%q，提醒 %v 次", bsA, bsB, n)
	if bsA != "normal" {
		t.Errorf("租户没有没付的账单、这台没有没扣的用量，老欠费只可能是到期没续上，付了续费单应清，得到 %q", bsA)
	}
	if bsB == "normal" {
		t.Errorf("老欠费没记起因、租户还有没付的账单，分不清是不是账单引起的，不应清")
	}
	if n != 1 {
		t.Errorf("没清的老欠费应发 1 次提醒要人工核对，实际 %v 次", n)
	}
}

// R2d：自动续费扣款排在账户行锁后面时，06:00 的欠费检查把它暂停、当场停了上游；扣款成功以后本地回到运行中，上游也要解除暂停。
func TestAutoRenewRacingOverdueSuspendUnsuspendsUpstream(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, ext := f.inst("r2d", time.Now().Add(-5*24*time.Hour).Truncate(time.Second))
	// 自动续费扣不上进了欠费（起因：到期没续上）、还在跑；宽限期已满；冷却已过；客户刚充了值
	f.exec(`UPDATE service_instances SET billing_status = 'overdue',
	        extra = jsonb_build_object('overdue_since', to_jsonb(NOW() - interval '4 days'), 'overdue_causes', '{"renew": true}'::jsonb)
	        WHERE id = $1`, si)
	f.exec(`UPDATE asset_accounts SET balance = 1000 WHERE id = $1`, f.acct)

	tx, err := globals.DB.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var pid int32
	if err := tx.QueryRow(f.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.ctx, `UPDATE asset_accounts SET updated_at = NOW() WHERE id = $1`, f.acct); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { runBillingCycleCheck(f.ctx, overdueRenewCfg); close(done) }()
	waitBlockedBy(t, f.ctx, pid, done) // 自动续费已经重读完（运行中 + 欠费），扣款排在账户行锁后面

	susp0, un0 := renewFakeCount("suspend", ext), renewFakeCount("unsuspend", ext)
	runOverdueCheck(f.ctx, overdueRenewCfg) // 宽限期满 → 欠费暂停，当场停上游
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	st, bs, exp := f.state(si)
	sus, un := renewFakeCount("suspend", ext)-susp0, renewFakeCount("unsuspend", ext)-un0
	t.Logf("本地 status=%d billing_status=%q 到期 %s；上游暂停 %d 次、解除暂停 %d 次", st, bs, exp.Local().Format("2006-01-02"), sus, un)
	if sus != 1 {
		t.Fatalf("前置不成立：欠费检查应已当场停了上游，实际暂停 %d 次", sus)
	}
	if st != repo.ServiceInstanceStatusActive || bs != "normal" {
		t.Fatalf("自动续费扣款成功，应恢复运行、清欠费，得到 status=%d %q", st, bs)
	}
	if un != 1 {
		t.Errorf("本地回到运行中，上游被欠费检查停了，应去上游解除暂停 1 次，实际 %d 次（钱扣了、机器停着）", un)
	}
}

// R2j：没有暂停标记的老暂停（这里是 2.6.0.0 以前流量超额停的）又欠了费：付了续费单清欠费，但不自动解封，发提醒。
func TestRenewLegacyUnmarkedSuspendNotResumed(t *testing.T) {
	f := newOverdueRenewFix(t)
	si, ext := f.inst("r2j", time.Now().Add(-time.Hour).Truncate(time.Second))
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - interval '3 days', billing_status = 'overdue',
	        extra = jsonb_build_object('traffic_over_action_done', 'suspend', 'overdue_since', to_jsonb(NOW() - interval '1 day'),
	                                   'overdue_causes', '{"renew": true}'::jsonb) WHERE id = $1`, si)
	alerts := keptAlerts(t)
	un0 := renewFakeCount("unsuspend", ext)
	f.pay(si)
	st, bs, _ := f.state(si)
	un, n := renewFakeCount("unsuspend", ext)-un0, keptAlerts(t)-alerts
	t.Logf("付完续费单：status=%d billing_status=%q，上游解除暂停 %d 次，提醒 %v 次", st, bs, un, n)
	if st != repo.ServiceInstanceStatusSuspended || un != 0 {
		t.Errorf("没有暂停标记的老暂停不应被续费自动解封（可能是流量超额停的）：status=%d 上游解除暂停 %d 次", st, un)
	}
	if bs != "normal" {
		t.Errorf("欠费是这台到期没续上引起的，续上了应清，得到 %q", bs)
	}
	if n != 1 {
		t.Errorf("没自动解封的老暂停应发 1 次提醒要人工核对，实际 %v 次", n)
	}
}
