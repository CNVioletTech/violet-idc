package billing_engine

// 后台实例详情「财务」保存时，到期时间和「下次扣费时间」怎么联动（weba2-01）。
//
// 后付费（含按小时）的机器：到期时间开通时写成首期结束，之后只有「下次扣费时间」跟着扣费往前走。
// 保存时改（或原样带回）到期时间，都不许动下次扣费时间，不然已经收过的时段会重新收一遍。
// 预付费的机器：到期时间、下次扣费时间、本期结束是同一条时间线，改一个三个一起变。
// 需要真实 PostgreSQL。

import (
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// billingTimes 一台机器的三个时间。
func (f *overdueRenewFix) billingTimes(id int64) (expires, next, cycleEnd time.Time) {
	f.t.Helper()
	if err := globals.DB.Pool.QueryRow(f.ctx,
		`SELECT expires_at, next_billing_at, current_cycle_end FROM service_instances WHERE id = $1`, id).
		Scan(&expires, &next, &cycleEnd); err != nil {
		f.t.Fatal(err)
	}
	return
}

// saveFinance 后台「财务」点保存：关自动续费，expire 不为空时一起带上到期时间。
func (f *overdueRenewFix) saveFinance(id int64, expire string) {
	f.t.Helper()
	off := false
	p := service_instance_service.BillingPatch{AutoRenew: &off}
	if expire != "" {
		p.ExpireAt = &expire
	}
	si := repo.NewServiceInstanceRepo().GetServiceInstance(f.ctx, id, f.tenant)
	if rc := service_instance_service.AdminUpdateBilling(f.ctx, si, p); rc != code.Success {
		f.t.Fatalf("AdminUpdateBilling 返回 %d", rc)
	}
	var auto bool
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT auto_renew FROM service_instances WHERE id = $1`, id).Scan(&auto); err != nil || auto {
		f.t.Fatalf("自动续费没关掉（auto_renew=%v err=%v）", auto, err)
	}
}

const adminTimeLayout = "2006-01-02 15:04:05"

// expireCases 保存时带的到期时间：不带 / 原样带回 / 真的改了。
var expireCases = []struct {
	name  string
	value func(expires time.Time) string
}{
	{"不带到期时间", func(time.Time) string { return "" }},
	{"原样带回", func(e time.Time) string { return e.In(time.Local).Format(adminTimeLayout) }},
	{"往后改", func(time.Time) string { return time.Now().AddDate(0, 6, 0).Format(adminTimeLayout) }},
	{"往前改", func(time.Time) string { return time.Now().AddDate(0, -6, 0).Format(adminTimeLayout) }},
}

// 按小时的机器：运行了 10 天、每小时都扣过，保存一次不会把扣过的小时再扣一遍。
func TestAdminBillingExpiry_HourlyNotChargedTwice(t *testing.T) {
	for _, c := range expireCases {
		t.Run(c.name, func(t *testing.T) {
			f := newOverdueRenewFix(t)
			f.setBalance("5000")
			start := time.Now().AddDate(0, 0, -10)
			id, _ := f.hourly("abe-h", start)
			f.exec(`UPDATE service_instances SET expires_at = next_billing_at, current_cycle_end = next_billing_at, auto_renew = true WHERE id = $1`, id)
			settle := func() {
				for i := 0; i < 6; i++ { // 一轮最多补 72 小时
					runHourlyBilling(f.ctx, overdueRenewCfg)
				}
			}
			settle()
			before := f.balance()
			if before.String() == "5000" {
				t.Fatal("对照不成立：小时扣费没跑起来")
			}
			exp, next, end := f.billingTimes(id)
			want := c.value(exp)
			f.saveFinance(id, want)
			exp2, next2, end2 := f.billingTimes(id)
			if !next2.Equal(next) || !end2.Equal(end) {
				t.Errorf("保存动了扣费进度：下次扣费 %s → %s，本期结束 %s → %s", next, next2, end, end2)
			}
			if want == "" {
				want = exp.In(time.Local).Format(adminTimeLayout)
			}
			if got := exp2.In(time.Local).Format(adminTimeLayout); got != want {
				t.Errorf("到期时间应是 %s，实际 %s", want, got)
			}
			settle()
			if after := f.balance(); !after.Equal(before) {
				t.Errorf("保存一次又扣了 %s 元", before.Sub(after))
			}
			dup := f.one(`SELECT COUNT(*) FROM (SELECT description FROM asset_transactions
				WHERE account_id = $1 AND description LIKE 'hourly billing si=%' GROUP BY description HAVING COUNT(*) > 1) x`, f.acct)
			if dup != 0 {
				t.Errorf("有 %d 个小时扣了两次", dup)
			}
		})
	}
}

// 后付费按月的机器：三个月都出过账了，保存一次不会把同样几个月再出一遍。
func TestAdminBillingExpiry_PostpaidNotInvoicedTwice(t *testing.T) {
	for _, c := range expireCases {
		t.Run(c.name, func(t *testing.T) {
			f := newOverdueRenewFix(t)
			f.setBalance("5000")
			t.Cleanup(func() {
				f.exec(`DELETE FROM invoice_items WHERE invoice_id IN (SELECT id FROM invoices WHERE tenant_id = $1)`, f.tenant)
				f.exec(`DELETE FROM invoices WHERE tenant_id = $1`, f.tenant)
			})
			first := time.Now().AddDate(0, -3, 1)
			id := f.one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
			                   billing_status, current_price, extra, auto_renew, purchased_at, next_billing_at, expires_at, current_cycle_end)
				VALUES ($1, $2, 'abe-m', '{}'::jsonb, 1, 'postpaid', 'monthly', 'normal', 100, '{}'::jsonb, true,
				        $3::timestamptz - interval '1 month', $3, $3, $3) RETURNING id`, f.tenant, f.pid, first)
			run := func() int64 {
				runInvoiceGeneration(f.ctx, overdueRenewCfg)
				runInvoiceAutoPay(f.ctx, overdueRenewCfg)
				return f.one(`SELECT COUNT(*) FROM invoice_items WHERE service_instance_id = $1`, id)
			}
			n1, b1 := run(), f.balance()
			if n1 == 0 {
				t.Fatal("对照不成立：没有出账")
			}
			exp, next, end := f.billingTimes(id)
			f.saveFinance(id, c.value(exp))
			if _, next2, end2 := f.billingTimes(id); !next2.Equal(next) || !end2.Equal(end) {
				t.Errorf("保存动了出账进度：下次出账 %s → %s，本期结束 %s → %s", next, next2, end, end2)
			}
			if n2, b2 := run(), f.balance(); n2 != n1 || !b2.Equal(b1) {
				t.Errorf("同样几个月又出了 %d 条账、又扣了 %s 元", n2-n1, b1.Sub(b2))
			}
		})
	}
}

// 预付费的机器照旧：真改了到期时间，三个时间一起变；原样带回的（页面只到秒、库里到微秒）不算改，微秒不丢。
func TestAdminBillingExpiry_PrepaidMovesTogether(t *testing.T) {
	f := newOverdueRenewFix(t)
	at := time.Now().AddDate(0, 1, 0).Truncate(time.Second).Add(123456 * time.Microsecond)
	id, _ := f.inst("abe-p", at)
	f.exec(`UPDATE service_instances SET next_billing_at = expires_at, current_cycle_end = expires_at WHERE id = $1`, id)

	f.saveFinance(id, at.In(time.Local).Format(adminTimeLayout))
	if exp, next, end := f.billingTimes(id); !exp.Equal(at) || !next.Equal(at) || !end.Equal(at) {
		t.Errorf("原样带回不算改：应都是 %s，实际 到期 %s、下次扣费 %s、本期结束 %s", at, exp, next, end)
	}

	want := at.AddDate(0, 2, 0).Truncate(time.Second)
	f.saveFinance(id, want.In(time.Local).Format(adminTimeLayout))
	if exp, next, end := f.billingTimes(id); !exp.Equal(want) || !next.Equal(want) || !end.Equal(want) {
		t.Errorf("预付费改到期时间三个一起变：应都是 %s，实际 到期 %s、下次扣费 %s、本期结束 %s", want, exp, next, end)
	}

	// 原来没有到期时间的（手工建的老机器），填上就生效
	f.exec(`UPDATE service_instances SET expires_at = NULL, next_billing_at = NULL, current_cycle_end = NULL WHERE id = $1`, id)
	f.saveFinance(id, want.In(time.Local).Format(adminTimeLayout))
	if exp, next, end := f.billingTimes(id); !exp.Equal(want) || !next.Equal(want) || !end.Equal(want) {
		t.Errorf("原来没有到期时间的填上：应都是 %s，实际 到期 %s、下次扣费 %s、本期结束 %s", want, exp, next, end)
	}
}
