package billing_engine

// 下游对接系统自己停的机器（暂停标记 downstream）也要走欠费、流量这两条线（以前只看「运行中」的）。
//
//   - 账单逾期：下游停着的一样标欠费；宽限期满换成欠费暂停的标记（下游就恢复不了，见 zjmfcompat 的对照）；
//   - 流量超额（策略是暂停）：下游停着的一样换成流量超额的标记；
//   - 付清 / 续费 / 自动续费 / 月初：平台这边的原因消掉以后回到下游自己的暂停，不替下游开机；
//   - 管理员封停不受影响：账单逾期照旧不标、月初也不解封。
// 需要真实 PostgreSQL。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/suspendreason"
)

const downstreamNote = suspendreason.TextDownstream + "：客户没续费"

// suspendAs 把实例改成已暂停、标记是 code。
func (f *overdueRenewFix) suspendAs(si int64, code, text string) {
	f.t.Helper()
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() - interval '2 days',
	        extra = jsonb_set(COALESCE(extra, '{}'::jsonb), ARRAY[$2::text], $3::jsonb) WHERE id = $1`,
		si, suspendreason.ExtraKey, suspendreason.JSON(code, text))
}

func (f *overdueRenewFix) wantState(what string, si int64, status int16, billing, code string) {
	f.t.Helper()
	st, bs, _ := f.state(si)
	c := f.suspCode(si)
	f.t.Logf("%s：status=%d billing=%q 标记=%q", what, st, bs, c)
	if st != status || bs != billing || c != code {
		f.t.Errorf("%s：应是 status=%d billing=%q 标记=%q，得到 status=%d billing=%q 标记=%q", what, status, billing, code, st, bs, c)
	}
}

// wantDownstreamBack 平台这边的原因消掉以后：回到下游自己的暂停，原来那句说明还在，没去上游开机。
func (f *overdueRenewFix) wantDownstreamBack(what string, si int64, ext string, un0 int) {
	f.t.Helper()
	f.wantState(what, si, repo.ServiceInstanceStatusSuspended, "normal", suspendreason.CodeDownstream)
	var text string
	var covered bool
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(extra->$2->>'text', ''), COALESCE((extra->$2) ? 'covered', false) FROM service_instances WHERE id = $1`,
		si, suspendreason.ExtraKey).Scan(&text, &covered); err != nil {
		f.t.Fatal(err)
	}
	if text != downstreamNote || covered {
		f.t.Errorf("%s：下游原来的说明应还在、不再带被盖住的那一份，得到 %q covered=%v", what, text, covered)
	}
	if n := renewFakeCount("unsuspend", ext) - un0; n != 0 {
		f.t.Errorf("%s：不该替下游去上游开机，发了 %d 次", what, n)
	}
}

func TestOverdueCoversDownstreamSuspend(t *testing.T) {
	f := newOverdueRenewFix(t)
	far := time.Now().Add(20 * 24 * time.Hour).Truncate(time.Second)
	own, ownExt := f.inst("ds-own", far)
	f.suspendAs(own, suspendreason.CodeDownstream, downstreamNote)
	admin, _ := f.inst("ds-admin", far)
	f.suspendAs(admin, suspendreason.CodeAdmin, "")
	running, _ := f.inst("ds-run", far)
	inv := f.invoice(0, time.Now().Add(-24*time.Hour))

	runOverdueCheck(f.ctx, overdueRenewCfg)
	f.wantState("账单逾期：下游停着的一样标欠费", own, 2, "overdue", suspendreason.CodeDownstream)
	f.wantState("账单逾期：管理员封停的照旧", admin, 2, "normal", suspendreason.CodeAdmin)
	f.wantState("账单逾期：运行中的照旧标欠费", running, 1, "overdue", "")

	// 宽限期满
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_since}', to_jsonb(NOW() - interval '10 days')) WHERE id = ANY($1)`, []int64{own, running})
	un0 := renewFakeCount("unsuspend", ownExt)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	f.wantState("宽限期满：下游停着的换成欠费暂停", own, 2, "grace_period", suspendreason.CodeOverdue)
	f.wantState("宽限期满：运行中的照旧欠费暂停", running, 2, "grace_period", suspendreason.CodeOverdue)

	// 保留期从欠费暂停这一刻算，不看下游早先停的时间：第二天不会被终止
	runOverdueCheck(f.ctx, overdueRenewCfg)
	f.wantState("保留期没满不终止", own, 2, "grace_period", suspendreason.CodeOverdue)

	f.exec(`UPDATE invoices SET status = 1 WHERE id = $1`, inv)
	RestoreTenantInstances(f.ctx, f.tenant)
	f.wantDownstreamBack("付清账单：回到下游自己的暂停", own, ownExt, un0)
	f.wantState("付清账单：运行中被停的照常恢复", running, 1, "normal", "")
	f.wantState("付清账单：管理员封停照旧", admin, 2, "normal", suspendreason.CodeAdmin)
}

// 到期没续上引起的欠费：客户付续费单、自动续费扣上，都回到下游自己的暂停；没有下游标记的照常恢复运行（对照）。
func TestRenewReturnsToDownstreamSuspend(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(fmt.Sprintf("自动续费=%v", auto), func(t *testing.T) {
			f := newOverdueRenewFix(t)
			past := time.Now().Add(-time.Hour).Truncate(time.Second)
			own, ownExt := f.inst(fmt.Sprintf("dsr-own%v", auto), past)
			f.suspendAs(own, suspendreason.CodeDownstream, downstreamNote)
			plain, plainExt := f.inst(fmt.Sprintf("dsr-pl%v", auto), past)
			runBillingCycleCheck(f.ctx, overdueRenewCfg) // 余额 0：扣不上 → 标欠费
			f.wantState("前置：下游停着的扣不上标欠费", own, 2, "overdue", suspendreason.CodeDownstream)
			f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_since}', to_jsonb(NOW() - interval '10 days')) WHERE id = ANY($1)`, []int64{own, plain})
			runOverdueCheck(f.ctx, overdueRenewCfg)
			f.wantState("宽限期满", own, 2, "grace_period", suspendreason.CodeOverdue)
			un0, pl0 := renewFakeCount("unsuspend", ownExt), renewFakeCount("unsuspend", plainExt)

			if auto {
				f.exec(`UPDATE asset_accounts SET balance = 1000 WHERE id = $1`, f.acct)
				f.exec(`UPDATE service_instances SET extra = extra - 'auto_renew_tried_at' WHERE id = ANY($1)`, []int64{own, plain})
				runBillingCycleCheck(f.ctx, overdueRenewCfg)
				if n := renewFakeCount("unsuspend", plainExt) - pl0; n != 1 {
					t.Errorf("对照：普通欠费暂停的自动续上应去上游开机一次，得到 %d 次", n)
				}
			} else {
				for _, id := range []int64{own, plain} {
					if !repo.NewServiceInstanceRepo().RenewServiceInstance(f.ctx, id, "monthly", 1) {
						t.Fatal("续费失败")
					}
				}
			}
			f.wantDownstreamBack("续上以后", own, ownExt, un0)
			f.wantState("对照：普通欠费暂停的续上就恢复", plain, 1, "normal", "")
		})
	}
}

func TestTrafficOverCoversDownstreamSuspend(t *testing.T) {
	f := newOverdueRenewFix(t)
	far := time.Now().Add(20 * 24 * time.Hour).Truncate(time.Second)
	month, next := time.Now().Format("2006-01"), time.Now().AddDate(0, 1, 0).Format("2006-01")
	over := func(name, action string) (int64, string) {
		si, ext := f.inst(name, far)
		f.exec(`UPDATE service_instances SET specs = jsonb_build_object('traffic_quota_gb', '100', 'traffic_over_action', $2::text) WHERE id = $1`, si, action)
		f.exec(`INSERT INTO instance_metrics (service_instance_id, tenant_id, traffic_used_gb, granularity, collected_at) VALUES ($1, $2, 500, 'raw', NOW())`, si, f.tenant)
		t.Cleanup(func() { f.exec(`DELETE FROM instance_metrics WHERE service_instance_id = $1`, si) })
		return si, ext
	}
	own, ownExt := over("tf-own", "suspend")
	f.suspendAs(own, suspendreason.CodeDownstream, downstreamNote)
	alertOnly, _ := over("tf-alert", "alert")
	f.suspendAs(alertOnly, suspendreason.CodeDownstream, downstreamNote)
	running, runExt := over("tf-run", "suspend")
	un0, run0 := renewFakeCount("unsuspend", ownExt), renewFakeCount("unsuspend", runExt)

	runTrafficQuotaCheck(f.ctx, overdueRenewCfg)
	f.wantState("超额：下游停着的换成流量超额", own, 2, "normal", suspendreason.CodeTraffic)
	f.wantState("超额：只提醒的策略，下游停着的不动", alertOnly, 2, "normal", suspendreason.CodeDownstream)
	f.wantState("超额：运行中的照旧停机", running, 2, "normal", suspendreason.CodeTraffic)

	trafficQuotaReset(f.ctx, next)
	f.wantDownstreamBack("月初：回到下游自己的暂停", own, ownExt, un0)
	f.wantState("月初：运行中被停的照常恢复", running, 1, "normal", "")
	if n := renewFakeCount("unsuspend", runExt) - run0; n != 1 {
		t.Errorf("月初恢复应去上游开机一次，得到 %d 次", n)
	}

	// 上月流量停过、后来被管理员封停（或下游自己停了）的，月初不能顺手解开
	for _, c := range []string{suspendreason.CodeAdmin, suspendreason.CodeDownstream} {
		si, ext := f.inst("tf-"+c, far)
		f.suspendAs(si, c, "")
		f.exec(`UPDATE service_instances SET extra = extra || jsonb_build_object('traffic_over_month', $2::text, 'traffic_over_action_done', 'suspend') WHERE id = $1`, si, month)
		n0 := renewFakeCount("unsuspend", ext)
		trafficQuotaReset(f.ctx, next)
		f.wantState("月初：现在是「"+c+"」停的不解", si, 2, "normal", c)
		if n := renewFakeCount("unsuspend", ext) - n0; n != 0 {
			t.Errorf("月初不该去上游开机，发了 %d 次", n)
		}
	}
}
