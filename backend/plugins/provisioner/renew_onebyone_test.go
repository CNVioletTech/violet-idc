package provisioner

// 魔方 V10、老魔方财务一期一期续、每期重读到期日（复查第三轮 S-B）——回环测试，连本地假上游。
//
// 原来 V10 按价目里的时长推算一期，一次算好 n 期一口气续完：推算的一期和上游实际续的一期不一样长时会多续一整期，
// 续到一半失败后重试也可能白多续一期。现在每续一期重读一次，够了就停。
// 两个假上游都能切「按日历续」「按固定天数续」（V10 实际按日历：价目时长按上游当前到期时间的日历算，见 zjmf.go），
// 月付、季付、年付各跑两种：连续续 4 次、续到一半失败后重试，断言上游被续的期数正好够（按这个上游实际怎么续算出来的
// 最少期数），不多不少。两个上游的到期时间都是 Unix 秒，「够」按 1 小时容差算（plugin.RenewToleranceExact，#100）。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

var renewMatrixCycles = []struct {
	local  string // 本地周期
	months int
	v10    string // V10 假上游价目里的周期名
}{{"monthly", 1, "1个月"}, {"quarterly", 3, "包季"}, {"annually", 12, "1年"}}

var renewMatrixStarts = []time.Time{
	time.Date(2027, 1, 10, 14, 30, 0, 0, cstZone),
	time.Date(2027, 1, 31, 14, 30, 0, 0, cstZone),
}

// shortSettle 把「续完重读还没往后走时隔多久再读」改短（默认合计 10 秒），测试结束还原。
func shortSettle(t *testing.T) {
	t.Helper()
	old := plugin.RenewSettleDelays
	plugin.RenewSettleDelays = []time.Duration{time.Millisecond, 2 * time.Millisecond, 2 * time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	t.Cleanup(func() { plugin.RenewSettleDelays = old })
}

// renewMinimal 按上游实际怎么续（step），从 from 起最少续几期才够到 need。
func renewMinimal(from, need time.Time, step func(time.Time) time.Time) int {
	n := 0
	for t := from; t.Before(need); t = step(t) {
		n++
	}
	return n
}

func TestZJMF_RenewOneByOne(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "456"}
	for _, c := range renewMatrixCycles {
		for _, calendar := range []bool{true, false} {
			for _, start := range renewMatrixStarts {
				name := fmt.Sprintf("%s/%s/%s", c.local, map[bool]string{true: "上游按日历续", false: "上游按固定天数续"}[calendar], start.Format("01-02"))
				t.Run(name, func(t *testing.T) {
					f, srv := newFakeZJMF(t)
					f.renewCalendar = calendar
					p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
					if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-1B1")); err != nil {
						t.Fatal(err)
					}
					h := f.hosts[456]
					h.due = start.Add(2 * time.Minute).Unix() // 上游比本地晚 2 分钟下单
					step := func(d time.Time) time.Time { return time.Unix(fzRenewStep(d.Unix(), c.v10, calendar), 0) }
					local := start
					renew := func(prev, until time.Time, periods int) (*plugin.RenewOutcome, error) {
						return p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: until, LocalFrom: prev, BillingCycle: c.local, Periods: periods})
					}

					// 连续续 4 次，每次本地续 1 期：每次都正好够
					for i := 1; i <= 4; i++ {
						prev := local
						local = local.AddDate(0, c.months, 0)
						want := renewMinimal(time.Unix(h.dueTime(), 0), local.Add(-plugin.RenewToleranceExact), step)
						before := h.renewed
						out, err := renew(prev, local, 1)
						if err != nil || h.renewed-before != want || out.Periods != want {
							t.Fatalf("第 %d 次续费：上游应续 %d 期（正好够），实际 %d 期 out=%+v err=%v", i, want, h.renewed-before, out, err)
						}
						if want > 0 && out.UpstreamAfter.Unix() != h.dueTime() {
							t.Fatalf("结果里的上游新到期应是重读到的: %v vs %v", out.UpstreamAfter, time.Unix(h.dueTime(), 0))
						}
					}

					// 客户一次续 3 期，上游续到第 2 期付款失败；重试：合起来正好够，不多续
					prev := local
					local = local.AddDate(0, 3*c.months, 0)
					want := renewMinimal(time.Unix(h.dueTime(), 0), local.Add(-plugin.RenewToleranceExact), step)
					before := h.renewed
					f.renewPays, f.failRenewPayAt = 0, 2
					if _, err := renew(prev, local, 3); err == nil || errors.Is(err, plugin.ErrNeedsManual) {
						t.Fatalf("续到一半失败应是普通错误（退避重试）: %v", err)
					}
					f.failRenewPayAt = 0
					if _, err := renew(prev, local, 3); err != nil {
						t.Fatal(err)
					}
					if got := h.renewed - before; got != want {
						t.Fatalf("续到一半失败后重试：合起来应续 %d 期（正好够），实际 %d 期", want, got)
					}
				})
			}
		}
	}
}

// V10：续完一期后重读失败就停（普通错误，重试时先读再续）；付了款到期日没往后走转人工，不接着续。
func TestZJMF_RenewOneByOneStops(t *testing.T) {
	shortReplayWindow(t)
	shortSettle(t)
	ctx := context.Background()
	f, srv := newFakeZJMF(t)
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-1B2")); err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{ExternalID: "456"}
	h := f.hosts[456]
	due := func() time.Time { return time.Unix(h.dueTime(), 0) }
	target := func(until time.Time) plugin.RenewTarget {
		return plugin.RenewTarget{Until: until, LocalFrom: due(), BillingCycle: "monthly", Periods: 3}
	}

	// 续完第 1 期后读主机详情失败：停在 1 期，普通错误；重试先读到已续的 1 期，只补剩下的 2 期
	f.failDetailAfterPay = true
	until := due().Add(85 * 24 * time.Hour)
	if _, err := p.RenewUntil(ctx, ref, target(until)); err == nil || errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 1 {
		t.Fatalf("重读失败应停在第 1 期、普通错误: renewed=%d err=%v", h.renewed, err)
	}
	f.failDetailAfterPay, f.failDetailOnce = false, false
	if out, err := p.RenewUntil(ctx, ref, target(until)); err != nil || out.Periods != 2 || h.renewed != 3 {
		t.Fatalf("重试应只补剩下的 2 期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}

	// 付了款到期日一直没变（没生效）：隔一会儿重读几次仍没变，停在 1 期，转人工
	f.freezeRenewDue = true
	if _, err := p.RenewUntil(ctx, ref, target(due().Add(85*24*time.Hour))); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 4 {
		t.Fatalf("到期日没往后走应停在 1 期、转人工: renewed=%d err=%v", h.renewed, err)
	}
	f.freezeRenewDue = false

	// 上游异步处理（复查第四轮 N-1）：每期付完前两次读到旧值、第三次读到新值 → 照样一期一期续够，不转人工
	f.renewLagReads = 2
	until = due().Add(85 * 24 * time.Hour) // 30 天一期，要 3 期
	if out, err := p.RenewUntil(ctx, ref, target(until)); err != nil || out.Periods != 3 || h.renewed != 7 {
		t.Fatalf("上游异步处理时应等到生效再判，续 3 期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	f.renewLagReads = 0
}

func TestFinance_RenewOneByOne(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "321"}
	for _, c := range renewMatrixCycles {
		for _, fixed := range []bool{false, true} {
			for _, start := range renewMatrixStarts {
				name := fmt.Sprintf("%s/%s/%s", c.local, map[bool]string{false: "上游按日历续", true: "上游按固定天数续"}[fixed], start.Format("01-02"))
				t.Run(name, func(t *testing.T) {
					f, srv := newFakeFinance(t)
					f.renewFixedDays = fixed
					h := &ffHost{id: 321, status: "Active", paid: true, due: start.Add(2 * time.Minute)}
					f.hosts[h.id] = h
					p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)
					step := func(d time.Time) time.Time { return ffRenewStep(d, c.local, fixed) }
					local := start
					renew := func(prev, until time.Time, periods int) (*plugin.RenewOutcome, error) {
						return p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: until, LocalFrom: prev, BillingCycle: c.local, Periods: periods})
					}

					for i := 1; i <= 4; i++ {
						prev := local
						local = local.AddDate(0, c.months, 0)
						want := renewMinimal(h.dueTime(), local.Add(-plugin.RenewToleranceExact), step)
						before := h.renewed
						out, err := renew(prev, local, 1)
						if err != nil || h.renewed-before != want || out.Periods != want || h.lastCycle != c.local && want > 0 {
							t.Fatalf("第 %d 次续费：上游应续 %d 期（正好够），实际 %d 期 out=%+v err=%v cycle=%s", i, want, h.renewed-before, out, err, h.lastCycle)
						}
					}

					prev := local
					local = local.AddDate(0, 3*c.months, 0)
					want := renewMinimal(h.dueTime(), local.Add(-plugin.RenewToleranceExact), step)
					before := h.renewed
					f.renewPays, f.failRenewPayAt = 0, 2
					if _, err := renew(prev, local, 3); err == nil || errors.Is(err, plugin.ErrNeedsManual) {
						t.Fatalf("续到一半失败应是普通错误（退避重试）: %v", err)
					}
					f.failRenewPayAt = 0
					if _, err := renew(prev, local, 3); err != nil {
						t.Fatal(err)
					}
					if got := h.renewed - before; got != want {
						t.Fatalf("续到一半失败后重试：合起来应续 %d 期（正好够），实际 %d 期", want, got)
					}
				})
			}
		}
	}
}

// 三种转售上游都在下续费单之前问一遍本地还要不要续（RenewTarget.StillWanted）：说不用了就不再下单、不再付款。
// 没设这个回调的照样续满，由上面的用例守着。
func TestRenewStopsWhenNoLongerWanted(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	start := time.Date(2027, 1, 10, 14, 30, 0, 0, cstZone)
	target := func(stopAt int) plugin.RenewTarget {
		asked := 0
		return plugin.RenewTarget{Until: start.AddDate(0, 6, 0), LocalFrom: start, BillingCycle: "monthly", Periods: 6,
			Params: map[string]any{"billing_type": "1", "billing_cycle": "1"},
			StillWanted: func(context.Context) (string, error) {
				if asked++; asked == stopAt {
					return "机器已经终止", nil
				}
				return "", nil
			}}
	}
	check := func(t *testing.T, renew func(plugin.RenewTarget) (*plugin.RenewOutcome, error), renewed func() int, stopAt, want int) {
		t.Helper()
		out, err := renew(target(stopAt))
		if err != nil || out.Stopped == "" || out.Periods != want || renewed() != want {
			t.Fatalf("应续 %d 期后停下：上游续了 %d 期 out=%+v err=%v", want, renewed(), out, err)
		}
		if out, err = renew(target(0)); err != nil || out.Stopped != "" || renewed() != 6 { // 对照：一直要续，补到 6 期
			t.Fatalf("应补满 6 期：上游续了 %d 期 out=%+v err=%v", renewed(), out, err)
		}
	}
	t.Run("魔方 V10", func(t *testing.T) {
		f, srv := newFakeZJMF(t)
		f.renewCalendar = true
		p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
		if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-STOP")); err != nil {
			t.Fatal(err)
		}
		h := f.hosts[456]
		h.due = start.Unix()
		check(t, func(tg plugin.RenewTarget) (*plugin.RenewOutcome, error) {
			return p.RenewUntil(ctx, plugin.ResourceRef{ExternalID: "456"}, tg)
		}, func() int { return h.renewed }, 3, 2)
	})
	t.Run("老魔方财务", func(t *testing.T) {
		f, srv := newFakeFinance(t)
		h := &ffHost{id: 321, status: "Active", paid: true, due: start}
		f.hosts[h.id] = h
		p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)
		check(t, func(tg plugin.RenewTarget) (*plugin.RenewOutcome, error) {
			return p.RenewUntil(ctx, plugin.ResourceRef{ExternalID: "321"}, tg)
		}, func() int { return h.renewed }, 3, 2)
	})
	t.Run("Smart 对接 Smart（一单带几期，下单前问一次）", func(t *testing.T) {
		f := &fakeUpstreamRenew{expire: start, upMonths: 1, pendingPeriods: map[int64]int{}}
		srv := httptest.NewServer(http.HandlerFunc(f.handler))
		t.Cleanup(srv.Close)
		p := newTestUpstream(srv.URL)
		check(t, func(tg plugin.RenewTarget) (*plugin.RenewOutcome, error) {
			return p.RenewUntil(ctx, plugin.ResourceRef{ExternalID: "501"}, tg)
		}, func() int { return f.renewedPeriods }, 1, 0)
	})
}
