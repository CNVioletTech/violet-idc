package billing_engine

// 续费的三处算到期日统一认周期写法（#116 R11）。
//
// 迁移把魔方的周期原样写进库：半年付是 semiannually、按天付是 daily。以前三处各写一张 switch、认法不一样：
//   - 手动续费（客户续费单、管理员后台续费都落到 repo.addCycle）不认 semiannually，半年付收半年的钱只续 1 个月；
//   - 续费预览（pricing_service.RenewalPreview）同样不认，显示的到期时间也错；
//   - 自动续费（addBillingCycleTime）认 semiannually，但 daily 和另外两处一样按 1 个月。
// 现在三处共用 pkg/billingcycle.Add：别名照 pricing_service.NormalizeCycle，daily = 加 1 天（乘期数），认不出的仍按月。
//
// 只连测试库（APP_DATABASE_URL），连不上就跳过。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// cycleWant 一种周期写法续 n 期以后应到的时间（三处必须都等于它）。
func cycleWant(base time.Time, cycle string, n int) time.Time {
	switch cycle {
	case "quarterly":
		return base.AddDate(0, 3*n, 0)
	case "semi_annually", "semiannually", "half_yearly", "6m":
		return base.AddDate(0, 6*n, 0)
	case "annually", "yearly":
		return base.AddDate(n, 0, 0)
	case "biennially":
		return base.AddDate(2*n, 0, 0)
	case "triennially":
		return base.AddDate(3*n, 0, 0)
	case "daily":
		return base.AddDate(0, 0, n)
	case "hourly":
		return base.Add(time.Duration(n) * time.Hour)
	}
	return base.AddDate(0, n, 0) // monthly 和认不出的写法：按月（宁可少延）
}

type cycleFx struct {
	*routefix.Fix
	uid, tid, pid int64
	c             *app.RequestContext
}

func newCycleFx(t *testing.T) *cycleFx {
	t.Helper()
	f := routefix.New(t)
	uid, tid := f.Tenant("cycle")
	return &cycleFx{Fix: f, uid: uid, tid: tid, pid: f.Product("manual", nil, "10.00"), c: f.Req(uid, tid)}
}

// inst 一台运行中的预付费实例：周期 cycle、到期 = 本周期结束 = expires、现价 price。
func (f *cycleFx) inst(cycle string, expires time.Time, price string) int64 {
	return f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, billing_status,
		current_price, auto_renew, purchased_at, expires_at, next_billing_at, current_cycle_end)
		VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', $4, 'normal', $5, false, NOW() - interval '60 days', $6, $6, $6) RETURNING id`,
		f.tid, f.pid, "周期测试-"+cycle, cycle, price, expires)
}

func (f *cycleFx) expires(id int64) time.Time {
	f.T.Helper()
	var t time.Time
	if err := globals.DB.Pool.QueryRow(f.Ctx, `SELECT expires_at FROM service_instances WHERE id = $1`, id).Scan(&t); err != nil {
		f.T.Fatal(err)
	}
	return t
}

// preview 续费预览显示的新到期时间。
func (f *cycleFx) preview(id int64, cycles int32) time.Time {
	f.T.Helper()
	resp, rc := pricing_service.Get().RenewalPreview(f.Ctx, f.c, &pricing.RenewalPreviewReq{ServiceInstanceId: id, Cycles: cycles})
	if rc != code.PricingSuccess && rc != code.Success {
		f.T.Fatalf("续费预览 si=%d: %d", id, rc)
	}
	return time.Unix(resp.NewExpiresAt, 0)
}

// customerRenew 客户自己续费：下续费单 → 记成已付 → 走开通（和支付成功以后一样），延长周期。
func (f *cycleFx) customerRenew(id int64, periods int32) {
	f.T.Helper()
	resp, rc := service_instance_service.Get().RenewServiceInstance(f.Ctx, f.c, &service_instance.RenewServiceInstanceReq{Id: id, Periods: &periods})
	if rc != code.Success {
		f.T.Fatalf("客户续费下单 si=%d: %d", id, rc)
	}
	f.Exec(`UPDATE orders SET status = 1, paid_at = NOW() WHERE id = $1`, resp.OrderId)
	if err := service_instance_service.ProvisionFromOrder(f.Ctx, resp.OrderId); err != nil {
		f.T.Fatalf("续费单开通 si=%d: %v", id, err)
	}
}

// adminRenew 管理员后台续费；billingCycle 是后台弹窗传的整型（0 = 没指定）。
func (f *cycleFx) adminRenew(id int64, billingCycle, periods int32) {
	f.T.Helper()
	if _, rc := service_instance_service.Get().AdminRenewServiceInstance(f.Ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{
		Id: id, BillingCycle: billingCycle, Periods: &periods}); rc != code.Success {
		f.T.Fatalf("管理员续费 si=%d: %d", id, rc)
	}
}

// 三处算到期日对齐（R11）：手动续费（repo，客户续费单和管理员后台续费都落到这里）、续费预览、自动续费，
// 同一种周期写法、同样的期数，算出来的到期时间必须一样。月底起算，AddDate 的进位口径也要一致。
func TestRenewCycleSameAcrossThreePaths(t *testing.T) {
	f := newCycleFx(t)
	base := time.Date(2027, 1, 31, 10, 0, 0, 0, time.Local)
	siRepo := repo.NewServiceInstanceRepo()
	for _, cyc := range []string{"monthly", "quarterly", "semi_annually", "semiannually", "half_yearly", "6m", "annually", "yearly",
		"biennially", "triennially", "daily", "hourly", "weird"} {
		for _, n := range []int32{1, 3} {
			want := cycleWant(base, cyc, int(n))
			id := f.inst(cyc, base, "10")
			if got := f.preview(id, n); !got.Equal(want) {
				t.Errorf("续费预览 %s ×%d：应到 %s，得到 %s", cyc, n, want.Format(time.DateTime), got.Local().Format(time.DateTime))
			}
			if !siRepo.RenewServiceInstance(f.Ctx, id, cyc, n) {
				t.Fatalf("手动续费 %s ×%d 失败", cyc, n)
			}
			if got := f.expires(id); !got.Equal(want) {
				t.Errorf("手动续费 %s ×%d：应到 %s，得到 %s", cyc, n, want.Format(time.DateTime), got.Local().Format(time.DateTime))
			}
		}
		if got, want := addBillingCycleTime(base, cyc), cycleWant(base, cyc, 1); !got.Equal(want) {
			t.Errorf("自动续费 %s：应到 %s，得到 %s", cyc, want.Format(time.DateTime), got.Format(time.DateTime))
		}
	}
}

// 验收 10（R11）：周期 semiannually 的迁移实例。客户手动续 1 期 → 到期日 +6 个月，续费预览显示的也是 +6 个月；
// 管理员后台续一样（弹窗没指定周期跟实例走，指定「按半年」也一样）。
func TestMigratedSemiannuallyRenewsSixMonths(t *testing.T) {
	f := newCycleFx(t)
	base := time.Now().Add(10 * 24 * time.Hour).Truncate(time.Second)
	want := base.AddDate(0, 6, 0)

	cust := f.inst("semiannually", base, "60")
	if got := f.preview(cust, 1); !got.Equal(want) {
		t.Errorf("续费预览续 1 期应显示 +6 个月（%s），得到 %s", want.Format(time.DateTime), got.Local().Format(time.DateTime))
	}
	f.customerRenew(cust, 1)
	if got := f.expires(cust); !got.Equal(want) {
		t.Errorf("客户手动续 1 期应 +6 个月到 %s，得到 %s", want.Format(time.DateTime), got.Local().Format(time.DateTime))
	}
	for _, bc := range []int32{0, 3} {
		id := f.inst("semiannually", base, "60")
		f.adminRenew(id, bc, 1)
		if got := f.expires(id); !got.Equal(want) {
			t.Errorf("管理员后台续 1 期（弹窗周期 %d）应 +6 个月到 %s，得到 %s", bc, want.Format(time.DateTime), got.Local().Format(time.DateTime))
		}
	}
}

// 验收 10（R11）：周期 daily 的迁移实例。手动续 1 期 +1 天、续 3 期 +3 天（客户和管理员一样；后台实例列表的续费弹窗对按天付
// 默认传「按月」，整型表达不了按天，跟实例自身周期走）；续费预览一致；自动续费 +1 天，提前量是半个周期 12 小时：
// 到期前 13 小时不续、11 小时续。
func TestMigratedDailyRenewsByDay(t *testing.T) {
	f := newCycleFx(t)
	base := time.Now().Add(5 * 24 * time.Hour).Truncate(time.Second)
	for _, n := range []int32{1, 3} {
		id := f.inst("daily", base, "2")
		if got, want := f.preview(id, n), base.AddDate(0, 0, int(n)); !got.Equal(want) {
			t.Errorf("续费预览续 %d 期应显示 +%d 天，得到 %s", n, n, got.Local().Format(time.DateTime))
		}
		f.customerRenew(id, n)
		if got, want := f.expires(id), base.AddDate(0, 0, int(n)); !got.Equal(want) {
			t.Errorf("客户手动续 %d 期应 +%d 天到 %s，得到 %s", n, n, want.Format(time.DateTime), got.Local().Format(time.DateTime))
		}
		for _, bc := range []int32{0, 1} {
			id := f.inst("daily", base, "2")
			f.adminRenew(id, bc, n)
			if got, want := f.expires(id), base.AddDate(0, 0, int(n)); !got.Equal(want) {
				t.Errorf("管理员后台续 %d 期（弹窗周期 %d）应 +%d 天，得到 %s", n, bc, n, got.Local().Format(time.DateTime))
			}
		}
	}

	// 自动续费：按天付、现价 2
	a := newAheadFx(t, "10")
	daily := func(name string, expires time.Time) (int64, string) {
		id := a.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, auto_renew, expires_at, next_billing_at, current_cycle_end, extra)
			VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'daily', 'normal', 2, true, $4, $4, $4, '{}'::jsonb) RETURNING id`,
			a.tenant, a.pid, name, expires)
		ext := fmt.Sprintf("ahead-%s-%s", name, a.sfx)
		a.exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, renewFakeName, ext)
		return id, ext
	}
	in13 := time.Now().Add(13 * time.Hour).Truncate(time.Second)
	id, ext := daily("daily-auto", in13)
	a.run()
	if r := a.row(id); !r.expires.Equal(in13) || a.charges(id) != 0 {
		t.Errorf("按天付到期前 13 小时（提前量 12 小时）不该续，得到 expires=%s 扣款 %d 笔", r.expires.Local().Format(time.DateTime), a.charges(id))
	}
	in11 := time.Now().Add(11 * time.Hour).Truncate(time.Second)
	a.exec(`UPDATE service_instances SET expires_at = $2, next_billing_at = $2, current_cycle_end = $2 WHERE id = $1`, id, in11)
	a.run()
	if r := a.row(id); !r.expires.Equal(in11.AddDate(0, 0, 1)) || a.balance() != "8.00" || renewFakeCount("renew", ext) != 1 {
		t.Errorf("按天付到期前 11 小时应续一天到 %s、扣 2、上游续费 1 次，得到 expires=%s 余额 %s 上游续费 %d 次",
			in11.AddDate(0, 0, 1).Format(time.DateTime), r.expires.Local().Format(time.DateTime), a.balance(), renewFakeCount("renew", ext))
	}
	a.run() // 紧接着下一分钟：续完一天离到期还有 35 小时，不该再续
	if a.charges(id) != 1 {
		t.Errorf("续上一天以后紧接着再跑不该再续，扣款 %d 笔", a.charges(id))
	}
}
