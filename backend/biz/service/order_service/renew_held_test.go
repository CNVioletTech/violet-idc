package order_service_test

// 转售商品约了降配又提前续费：续的那几期按降配后的价付的，上游不能全按还没降的高配续，要等原到期日过了、变配做完再续。
// 但是不论变配成不成，客户付过钱的机器都不能在上游到期：上游没盖过原到期日的，付款时先续一期。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/pkg/code"
)

const day = 24 * time.Hour

var lowCPU = map[string]any{"cpu": "2"} // 30 元 / 月

// cpuReseller 转售商品：10 元 + 10 元 / 核。
func (s *shop) cpuReseller() int64 {
	pid := s.reseller("10")
	s.SelectSpec(pid, "cpu", "2", "4", "8")
	s.priceItem(s.planOf(pid), "cpu", "per_unit", "10")
	return pid
}

// held 买一台 8 核（90 元 / 月）的转售机器，上游到期日 = 本地到期日 + gap。
func (s *shop) held(pid int64, gap time.Duration) int64 {
	s.T.Helper()
	si := s.buy(pid, map[string]any{"cpu": "8"}, 1)
	s.ready(si)
	resellCalls(1)
	resellReset()
	s.upstreamEnds(si, gap)
	return si
}

func upstreamGot(t *testing.T, when string, want ...string) {
	t.Helper()
	if got := resellCalls(len(want)); strings.Join(got, " → ") != strings.Join(want, " → ") {
		t.Errorf("%s：上游收到 %v，应为 %v", when, got, want)
	}
}

// settled 上游已经续到本地到期日（按月续的上游，差不到 24 小时算够），也没有多续一期以上；机器上不留标记。
func (s *shop) settled(si int64) {
	s.T.Helper()
	st := s.state(si)
	if ahead := resellLeft() - time.Until(st.Expires); ahead < -day || ahead > 32*day {
		s.T.Errorf("上游比本地晚到期 %v", ahead)
	}
	if strings.Contains(st.Extra, "pending_") {
		s.T.Errorf("标记没去掉：%s", st.Extra)
	}
}

func TestRenewWithDowngrade_Upstream(t *testing.T) {
	s := newShop(t, "held")
	pid := s.cpuReseller()
	run := func(name string, f func(t *testing.T, s *shop, si int64)) {
		t.Run(name, func(t *testing.T) {
			s := s.on(t)
			f(t, s, s.held(pid, 30*time.Minute))
		})
	}

	run("手动提前续 12 期", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		if amt := s.renew(si, 12); amt != "306.00" {
			t.Errorf("应付 %s", amt)
		}
		upstreamGot(t, "付款以后：先续一期盖过原到期日", "续 1 期")
		s.walk(si, 5, day)
		upstreamGot(t, "原到期日以前：不再续", "续 1 期")
		s.age(si, "27 days")
		s.tick()
		upstreamGot(t, "过了原到期日", "续 1 期", "变配", "续 11 期")
		if st := s.state(si); resellSpecs()["cpu"] != "2" || st.Price != "30.00" {
			t.Errorf("上游收到 %v，本地单价 %s", resellSpecs(), st.Price)
		}
		s.settled(si)
		s.tick()
		upstreamGot(t, "再跑一轮不重复续", "续 1 期", "变配", "续 11 期")
	})
	run("分两次提前续：第二次付款时上游已经盖过了，不再续", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 1)
		s.renew(si, 3)
		upstreamGot(t, "付款以后", "续 1 期")
		s.age(si, "32 days")
		s.tick()
		upstreamGot(t, "过了原到期日", "续 1 期", "变配", "续 3 期")
		s.settled(si)
	})
	run("上游本来就比原到期日晚很多：付款时不续", func(t *testing.T, s *shop, si int64) {
		s.upstreamEnds(si, 10*day)
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		s.tick()
		upstreamGot(t, "付款以后")
		s.age(si, "32 days")
		s.tick()
		upstreamGot(t, "过了原到期日", "变配", "续 12 期")
		s.settled(si)
	})
	run("自动续费提前续", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
		s.walk(si, 1, time.Until(s.state(si).Expires)-time.Hour) // 还剩 1 小时到期
		upstreamGot(t, "扣款以后", "续 1 期")
		if st := s.state(si); time.Until(st.Expires) < day || st.Price != "90.00" {
			t.Fatalf("前提：应已自动续上、还没降 到期 %s 单价 %s", st.Expires, st.Price)
		}
		s.Exec(`UPDATE service_instances SET auto_renew = false WHERE id = $1`, si)
		s.walk(si, 1, 2*time.Hour)
		upstreamGot(t, "过了原到期日", "续 1 期", "变配")
		s.settled(si)
	})
	run("后台又续了一期", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 1)
		if _, rc := service_instance_service.Get().AdminRenewServiceInstance(s.Ctx, s.Req(s.uid, s.tid), &service_instance.AdminRenewServiceInstanceReq{Id: si}); rc != code.Success {
			t.Fatalf("后台续费 code=%d", rc)
		}
		upstreamGot(t, "后台续费以后", "续 1 期")
		s.age(si, "32 days")
		s.tick()
		upstreamGot(t, "过了原到期日", "续 1 期", "变配", "续 1 期")
		s.settled(si)
	})
	run("之后又升配：降配作废，马上续到本地到期日", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 3)
		oid, _ := s.mustUpgradeOrder(si, map[string]any{"cpu": "8"})
		s.mustPay(oid)
		s.tick()
		upstreamGot(t, "升配以后", "续 1 期", "变配", "续 2 期")
		if p := s.state(si).Price; p != "90.00" {
			t.Errorf("单价 %s", p)
		}
		s.settled(si)
	})
	run("变配一直没成：到期前一天续下一期；处理好以后剩下的一次续完", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		resellSet(resellMode{failChange: true})
		if down := s.walk(si, 45, day); down != 0 {
			t.Errorf("停了 %d 天", down)
		}
		upstreamGot(t, "过了半个月", "续 1 期", "变配失败")
		if down := s.walk(si, 30, day); down != 0 {
			t.Errorf("停了 %d 天", down)
		}
		upstreamGot(t, "又过了一个月", "续 1 期", "变配失败", "续 1 期")
		// 站长在上游改好、把任务关掉
		s.Exec(`UPDATE provision_tasks SET status = 'succeeded' WHERE service_instance_id = $1 AND verb = 'changeplan'`, si)
		s.tick()
		upstreamGot(t, "处理好以后", "续 1 期", "变配失败", "续 1 期", "续 10 期")
		s.settled(si)
	})
	run("对照：没约降配的，付款就全续", func(t *testing.T, s *shop, si int64) {
		s.renew(si, 3)
		upstreamGot(t, "付款以后", "续 3 期")
		s.settled(si)
	})
	run("对照：到期以后才续的，当场变配、续上游", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.age(si, "33 days")
		s.tick()
		s.renew(si, 1)
		upstreamGot(t, "付款以后", "变配", "续 1 期")
		s.settled(si)
	})
	run("对照：升级以前提前续的，上游当时就续了", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 1)
		s.Exec(`UPDATE service_instances SET extra = extra #- '{pending_defer,owed_from}' #- '{pending_defer,upstream_due}' WHERE id = $1`, si)
		s.age(si, "32 days")
		s.tick()
		upstreamGot(t, "过了原到期日", "续 1 期", "变配")
		if st := s.state(si); st.Price != "30.00" || strings.Contains(st.Extra, "pending_") {
			t.Errorf("单价 %s extra=%s", st.Price, st.Extra)
		}
	})
	run("对照：已经终止的不再去上游续", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		s.Exec(`UPDATE service_instances SET status = 4 WHERE id = $1`, si)
		s.walk(si, 4, 10*day)
		upstreamGot(t, "终止以后", "续 1 期")
	})
}

// 上游比本地早到期、晚到期，上游到期以后不受理变配，变配一直不成：客户付过的时间里上游一刻都不能停。
func TestRenewWithDowngrade_NeverStopped(t *testing.T) {
	s := newShop(t, "heldstop")
	pid := s.cpuReseller()
	for _, gap := range []time.Duration{-7 * day, -20 * time.Hour, -50 * time.Minute, 0, 2 * time.Hour, 30 * time.Hour, 3 * day} {
		for _, mode := range []resellMode{{}, {strict: true}, {failChange: true}} {
			t.Run(fmt.Sprintf("上游%+v、到期后不受理变配=%v、变配一直不成=%v", gap, mode.strict, mode.failChange), func(t *testing.T) {
				s := s.on(t)
				si := s.held(pid, gap)
				s.downgrade(si, lowCPU)
				s.renew(si, 6)
				resellSet(mode)
				down := s.walk(si, 1, time.Until(s.state(si).Expires.AddDate(0, -6, 0))-8*day)
				down += s.walk(si, 9*24, time.Hour) // 原到期日前后按小时走
				down += s.walk(si, 90, day)
				if down != 0 {
					t.Errorf("停了 %d 格；上游收到 %v", down, resellCalls(0))
				}
				if ahead := resellLeft() - time.Until(s.state(si).Expires); mode.failChange != (ahead < -2*day) {
					t.Errorf("上游比本地晚到期 %v；上游收到 %v", ahead, resellCalls(0)) // 变配能成的已经续完，不成的只续到快用完
				}
				if n := strings.Count(strings.Join(resellCalls(0), " "), "变配"); n != 1 {
					t.Errorf("变配发了 %d 次", n)
				}
			})
		}
	}
	t.Run("自动续费", func(t *testing.T) {
		s := s.on(t)
		si := s.held(pid, -20*time.Hour)
		s.downgrade(si, lowCPU)
		s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
		down := s.walk(si, 1, time.Until(s.state(si).Expires)-26*time.Hour)
		if down += s.walk(si, 30, time.Hour); down != 0 {
			t.Errorf("停了 %d 小时；上游收到 %v", down, resellCalls(0))
		}
	})
	t.Run("第一次降配在上游卡住，又约了一次、又提前续", func(t *testing.T) {
		s := s.on(t)
		si := s.held(pid, time.Minute)
		s.downgrade(si, map[string]any{"cpu": "4"})
		s.renew(si, 6)
		resellSet(resellMode{failChange: true})
		down := s.walk(si, 32, day)
		s.downgrade(si, lowCPU)
		s.renew(si, 1)
		if down += s.walk(si, 120, day); down != 0 {
			t.Errorf("停了 %d 天；上游收到 %v", down, resellCalls(0))
		}
		// 第一次的变配处理好了：续到第二次降配生效那天多一点；第二次也生效以后续完
		s.Exec(`UPDATE provision_tasks SET status = 'succeeded' WHERE service_instance_id = $1 AND verb = 'changeplan'`, si)
		resellSet(resellMode{})
		if down = s.walk(si, 65, day); down != 0 {
			t.Errorf("处理好以后停了 %d 天", down)
		}
		if st := s.state(si); st.Price != "30.00" || resellSpecs()["cpu"] != "2" {
			t.Errorf("单价 %s，上游规格 %v", st.Price, resellSpecs())
		}
		s.settled(si)
	})
	t.Run("对照：没约降配", func(t *testing.T) {
		s := s.on(t)
		si := s.held(pid, -20*time.Hour)
		s.renew(si, 12)
		if down := s.walk(si, 40, day); down != 0 {
			t.Errorf("停了 %d 天", down)
		}
	})
}

// 中间断掉、连不上、读不到到期日：都不能漏续，也不能多续。
func TestRenewWithDowngrade_Interrupted(t *testing.T) {
	s := newShop(t, "heldcrash")
	pid := s.cpuReseller()
	run := func(name string, f func(t *testing.T, s *shop, si int64)) {
		t.Run(name, func(t *testing.T) {
			s := s.on(t)
			f(t, s, s.held(pid, 0))
		})
	}
	run("付款以后还没去上游，进程没了：到期任务补上", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		if _, err := repo.NewServiceInstanceRepo().RenewServiceInstanceOutcome(s.Ctx, si, "monthly", 12); err != nil {
			t.Fatal(err)
		}
		upstreamGot(t, "只写了本地")
		s.tick()
		upstreamGot(t, "到期任务", "续 1 期")
		s.tick()
		upstreamGot(t, "不重复续", "续 1 期")
	})
	run("降配生效、上游续上了，标记还没去掉就断了：重跑不多续", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		s.age(si, "32 days")
		mark := s.text(`SELECT (extra->'pending_defer')::text FROM service_instances WHERE id = $1`, si)
		s.tick()
		upstreamGot(t, "过了原到期日", "续 1 期", "变配", "续 11 期")
		s.Exec(`UPDATE service_instances SET extra = extra || jsonb_build_object('pending_defer', $2::jsonb) WHERE id = $1`, si, mark)
		s.tick()
		upstreamGot(t, "重跑一轮", "续 1 期", "变配", "续 11 期")
		s.settled(si)
	})
	run("降配生效、标记还在，补续之前断了：下一轮补上", func(t *testing.T, s *shop, si int64) {
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		s.age(si, "32 days")
		service_instance_service.ApplyPendingSpecs(s.Ctx, si) // 应用完降配，进程没了
		s.tick()
		upstreamGot(t, "下一轮", "续 1 期", "变配", "续 11 期")
		s.settled(si)
	})
	run("付款时连不上上游：排队重试，不每分钟各来一条", func(t *testing.T, s *shop, si int64) {
		resellSet(resellMode{failRenew: true})
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		for range 3 {
			s.tick()
		}
		if n := s.ID(`SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew'`, si); n != 1 {
			t.Errorf("续费同步任务 %d 条，应为 1 条", n)
		}
		resellSet(resellMode{})
		id := s.ID(`SELECT id FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew'`, si)
		if err := service_instance_service.RetryTaskByID(s.Ctx, id, service_instance_service.TaskActor{}); err != nil {
			t.Fatal(err)
		}
		upstreamGot(t, "重试以后", "续 1 期")
		s.tick()
		upstreamGot(t, "不重复续", "续 1 期")
	})
	run("续费同步还在排队、正在执行：不另起一条", func(t *testing.T, s *shop, si int64) {
		resellSet(resellMode{failRenew: true})
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		for _, status := range []string{"queued", "running"} {
			s.Exec(`UPDATE provision_tasks SET status = $2, next_run_at = NOW() + interval '1 hour' WHERE service_instance_id = $1 AND verb = 'renew'`, si, status)
			s.tick()
			s.tick()
			if n := s.ID(`SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew'`, si); n != 1 {
				t.Fatalf("%s：续费同步任务 %d 条，应为 1 条", status, n)
			}
		}
	})
	run("一直续不上、待人工：上游快到期了隔几小时自己再试，不用等人点", func(t *testing.T, s *shop, si int64) {
		resellSet(resellMode{failRenew: true})
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		giveUp := func() { // 重试用尽
			s.Exec(`UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE service_instance_id = $1 AND verb = 'renew' AND status = 'failed'`, si)
		}
		tried := func() string {
			return s.text(`SELECT string_agg(attempts || '/' || max_attempts, ' ') FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew'`, si)
		}
		giveUp()
		s.walk(si, 20, day)
		if got := tried(); got != "5/5" {
			t.Errorf("离上游到期还有 10 天：%s，应等人处理", got)
		}
		s.walk(si, 1, resellLeft()-20*time.Hour)
		if got := tried(); got != "1/5" {
			t.Errorf("快到期了：%s，应自己重试一次", got)
		}
		giveUp()
		s.walk(si, 1, time.Hour)
		if got := tried(); got != "5/5" {
			t.Errorf("才过 1 小时：%s，不该又试", got)
		}
		resellSet(resellMode{})
		if down := s.walk(si, 30, time.Hour); down != 0 {
			t.Errorf("能连上以后还是停了 %d 小时", down)
		}
	})
	run("读不到上游到期日：按没盖过处理，先续一期；之后每期用完前再续一期", func(t *testing.T, s *shop, si int64) {
		resellSet(resellMode{blind: true})
		s.downgrade(si, lowCPU)
		s.renew(si, 12)
		upstreamGot(t, "付款以后", "按期数续 1 期")
		if down := s.walk(si, 100, day); down != 0 {
			t.Errorf("停了 %d 天；上游收到 %v", down, resellCalls(0))
		}
		if got := strings.Join(resellCalls(0), " → "); got != "按期数续 1 期 → 变配 → 按期数续 1 期 → 按期数续 1 期" {
			t.Errorf("上游收到 %s", got)
		}
		resellSet(resellMode{})
		s.Exec(`UPDATE provision_tasks SET status = 'succeeded' WHERE service_instance_id = $1 AND status = 'failed'`, si) // 人工处理完了
		s.walk(si, 40, day)
		s.settled(si) // 又读得到了：按读到的补齐，不多续
	})
	run("对照：没约降配的读不到到期日，照旧待人工，不盲续", func(t *testing.T, s *shop, si int64) {
		resellSet(resellMode{blind: true})
		s.renew(si, 12)
		upstreamGot(t, "付款以后")
		if n := s.ID(`SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew' AND status = 'failed' AND attempts >= max_attempts`, si); n != 1 {
			t.Errorf("待人工的任务 %d 条", n)
		}
	})
}
