package plugin

// 一期一期续、每期重读到期日（复查第三轮 S-B）。
//
// 原来按价目推算「一期多长」一次算好 n 期再一口气续完：V10 价目是固定天数（季付 90 天、年付 365 天），上游实际若按
// 日历续，会多续一整期；续到一半失败后重试也可能白多续一期。现在每续一期重读一次，够了就停。
// 这里用一个假上游（按日历续 / 按固定天数续两种）把月付、季付、年付各种下单日、连续续 8 次、上游自己续过、
// 续到一半失败后重试都走一遍，断言上游被续的期数正好够、不多不少。

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// simUpstream 假上游：续一期按日历（加 months 个月）或按固定天数（加 days 天）往后推。
type simUpstream struct {
	due      time.Time
	months   int
	days     int
	calendar bool
	calls    int // 续费调用次数（含失败的）
	renewed  int // 真续上的期数
	failAt   int // 第几次续费调用失败（不生效）；0 = 不失败
}

func (u *simUpstream) step(t time.Time) time.Time {
	if u.calendar {
		return t.AddDate(0, u.months, 0)
	}
	return t.Add(time.Duration(u.days) * 24 * time.Hour)
}

func (u *simUpstream) read() (time.Time, error) { return u.due, nil }

func (u *simUpstream) renewOne() error {
	u.calls++
	if u.failAt > 0 && u.calls == u.failAt {
		return errors.New("上游余额不足（测试）")
	}
	u.due = u.step(u.due)
	u.renewed++
	return nil
}

// minimal 按这个上游实际怎么续，从 from 起最少续几期才够到 need。
func (u *simUpstream) minimal(from, need time.Time) int {
	n := 0
	for t := from; t.Before(need); t = u.step(t) {
		n++
	}
	return n
}

func TestRenewOneByOneExactPeriods(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	cycles := []struct {
		name   string
		months int
		days   int
	}{{"月付", 1, 30}, {"季付", 3, 90}, {"年付", 12, 365}}
	starts := []time.Time{
		time.Date(2027, 1, 10, 14, 30, 0, 0, loc),
		time.Date(2027, 1, 31, 14, 30, 0, 0, loc),
		time.Date(2028, 2, 29, 14, 30, 0, 0, loc),
	}
	estimateDiffers := 0 // 原来一次推算的期数和正好够的期数不一样的情况（证明这些用例确实测到了 S-B）
	for _, c := range cycles {
		for _, calendar := range []bool{true, false} {
			model := map[bool]string{true: "上游按日历续", false: "上游按固定天数续"}[calendar]
			// 插件按什么推算一期：V10 用价目里的固定天数，老财务用日历月
			for _, estCalendar := range []bool{false, true} {
				for _, start := range starts {
					name := fmt.Sprintf("%s/%s/按%s推算/%s 下单", c.name, model, map[bool]string{true: "日历", false: "天数"}[estCalendar], start.Format("01-02"))
					at := func(from time.Time) func(int) time.Time {
						if estCalendar {
							return MonthsStep(from, c.months)
						}
						return DurationStep(from, time.Duration(c.days)*24*time.Hour)
					}
					up := &simUpstream{due: start.Add(2 * time.Minute), months: c.months, days: c.days, calendar: calendar}
					local := start

					// 第一次同步 + 连续再续 8 次，每次本地续 1 期
					for i := 0; i < 9; i++ {
						prev := local
						local = local.AddDate(0, c.months, 0)
						tg := RenewTarget{Until: local, LocalFrom: prev}
						from := up.due
						need := local.Add(-RenewTarget{}.tolerance(at(from)(1).Sub(from)))
						want := up.minimal(from, need)
						if est, _, err := RenewPeriods(from, tg, at(from)); err == nil && est != want {
							estimateDiffers++
						}
						before := up.renewed
						out, err := RenewOneByOne(context.Background(), from, tg, at(from), up.read, up.renewOne)
						if err != nil {
							t.Fatalf("%s 第 %d 次续费: %v", name, i+1, err)
						}
						if got := up.renewed - before; got != want || out.Periods != want {
							t.Fatalf("%s 第 %d 次续费：上游应续 %d 期（正好够），实际 %d 期", name, i+1, want, got)
						}
						if want > 0 && !out.UpstreamAfter.Equal(up.due) {
							t.Fatalf("%s：结果里的上游新到期应是重读到的 %s，得到 %s", name, up.due, out.UpstreamAfter)
						}
					}

					// 上游自己先续了一期，本地再续 1 期：只补正好够的（按日历续的上游就是 0 期）
					up.due = up.step(up.due)
					prev := local
					local = local.AddDate(0, c.months, 0)
					from := up.due
					want := up.minimal(from, local.Add(-RenewTarget{}.tolerance(at(from)(1).Sub(from))))
					before := up.renewed
					if _, err := RenewOneByOne(context.Background(), from, RenewTarget{Until: local, LocalFrom: prev}, at(from), up.read, up.renewOne); err != nil || up.renewed-before != want {
						t.Fatalf("%s 上游自己续过：应续 %d 期，实际 %d 期 err=%v", name, want, up.renewed-before, err)
					}
					if calendar && want != 0 {
						t.Fatalf("%s 上游按日历自己续过一期，不应再续，得到 %d", name, want)
					}

					// 客户一次续 3 期，上游续到第 2 期失败；重试：合起来正好够，不多续
					prev = local
					local = local.AddDate(0, 3*c.months, 0)
					tg := RenewTarget{Until: local, LocalFrom: prev, Periods: 3}
					from = up.due
					want = up.minimal(from, local.Add(-RenewTarget{}.tolerance(at(from)(1).Sub(from))))
					before = up.renewed
					up.calls, up.failAt = 0, 2
					if _, err := RenewOneByOne(context.Background(), from, tg, at(from), up.read, up.renewOne); err == nil || errors.Is(err, ErrNeedsManual) {
						t.Fatalf("%s 续到一半失败应是普通错误（退避重试）: %v", name, err)
					}
					up.failAt = 0
					if _, err := RenewOneByOne(context.Background(), up.due, tg, at(up.due), up.read, up.renewOne); err != nil {
						t.Fatalf("%s 重试: %v", name, err)
					}
					if got := up.renewed - before; got != want {
						t.Fatalf("%s 续到一半失败后重试：合起来应续 %d 期（正好够），实际 %d 期", name, want, got)
					}
				}
			}
		}
	}
	if estimateDiffers == 0 {
		t.Fatal("这组用例里原来一次推算的期数都和正好够的一样，没测到 S-B")
	}
	t.Logf("原来一次推算的期数和正好够的不一样的情况：%d 次（现在都续得正好）", estimateDiffers)
}

// shortSettle 把「续完重读还没往后走时隔多久再读」改短（默认合计 10 秒），测试结束还原。
func shortSettle(t *testing.T) {
	t.Helper()
	old := RenewSettleDelays
	RenewSettleDelays = []time.Duration{time.Millisecond, 2 * time.Millisecond, 2 * time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	t.Cleanup(func() { RenewSettleDelays = old })
}

// 读不到就停、到期日没往后走转人工、上游一期远比价目短时续到上限就停。
func TestRenewOneByOneStops(t *testing.T) {
	shortSettle(t)
	from := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	tg := RenewTarget{Until: from.AddDate(0, 3, 0), LocalFrom: from}
	month := MonthsStep(from, 1)

	// 续完一期后重读失败：停下返回普通错误（重试时先读再续），不接着续
	calls := 0
	_, err := RenewOneByOne(context.Background(), from, tg, month,
		func() (time.Time, error) { return time.Time{}, errors.New("读上游超时（测试）") },
		func() error { calls++; return nil })
	if err == nil || errors.Is(err, ErrNeedsManual) || calls != 1 {
		t.Fatalf("重读失败应停在第 1 期、普通错误: calls=%d err=%v", calls, err)
	}
	// 读到要人处理的（字段没了）：停下，转人工
	calls = 0
	_, err = RenewOneByOne(context.Background(), from, tg, month,
		func() (time.Time, error) {
			return time.Time{}, fmt.Errorf("%w：没有到期日（测试）", ErrNeedsManual)
		},
		func() error { calls++; return nil })
	if !errors.Is(err, ErrNeedsManual) || calls != 1 {
		t.Fatalf("重读到要人处理的应停在第 1 期、转人工: calls=%d err=%v", calls, err)
	}
	// 付了款到期日没往后走（没生效 / 上游不马上更新）：转人工，不接着续
	calls = 0
	_, err = RenewOneByOne(context.Background(), from, tg, month,
		func() (time.Time, error) { return from, nil },
		func() error { calls++; return nil })
	if !errors.Is(err, ErrNeedsManual) || calls != 1 {
		t.Fatalf("到期日没往后走应停在第 1 期、转人工: calls=%d err=%v", calls, err)
	}
	// 上游每期只加 1 天（价目说一个月）：续到「估的期数 + 1」还不够就停，转人工
	calls = 0
	due := from
	_, err = RenewOneByOne(context.Background(), from, tg, month,
		func() (time.Time, error) { return due, nil },
		func() error { calls++; due = due.AddDate(0, 0, 1); return nil })
	if !errors.Is(err, ErrNeedsManual) || calls != 4 {
		t.Fatalf("上游一期远比价目短，续到估的 3 期 + 1 就该停、转人工: calls=%d err=%v", calls, err)
	}
	// 估出来就超上限的，一期都不续
	calls = 0
	_, err = RenewOneByOne(context.Background(), from, RenewTarget{Until: from.AddDate(0, 1, 0), LocalFrom: from}, DurationStep(from, time.Hour),
		func() (time.Time, error) { return due, nil }, func() error { calls++; return nil })
	if !errors.Is(err, ErrNeedsManual) || calls != 0 {
		t.Fatalf("估出来超上限应一期都不续: calls=%d err=%v", calls, err)
	}
	// 已经够了（只差不到容差）：不续
	calls = 0
	if out, err := RenewOneByOne(context.Background(), from, RenewTarget{Until: from.Add(time.Hour), LocalFrom: from}, month,
		func() (time.Time, error) { return from, nil }, func() error { calls++; return nil }); err != nil || out.Periods != 0 || calls != 0 {
		t.Fatalf("只差不到容差不应续: out=%+v calls=%d err=%v", out, calls, err)
	}
}

// 一次调用就续好几期的（通用上游）续完核对：没往后走、续完还不够转人工；比预计的还晚（从今天起续）不算对不上。
func TestRenewVerify(t *testing.T) {
	before := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	tg := RenewTarget{Until: before.AddDate(0, 3, 0), LocalFrom: before}
	at := MonthsStep(before, 1)
	for _, c := range []struct {
		name   string
		got    time.Time
		manual bool
	}{
		{"正好够", before.AddDate(0, 3, 0), false},
		{"差半天（容差内）", before.AddDate(0, 3, 0).Add(-12 * time.Hour), false},
		{"比预计晚（上游从今天起续）", before.AddDate(0, 3, 20), false},
		{"没往后走", before, true},
		{"只续上一期", before.AddDate(0, 1, 0), true},
		{"远得不合理", before.AddDate(50, 0, 0), true},
	} {
		if err := RenewVerify(before, c.got, 3, tg, at); errors.Is(err, ErrNeedsManual) != c.manual || (err != nil && !c.manual) {
			t.Errorf("%s：err=%v，想要转人工=%v", c.name, err, c.manual)
		}
	}
}

// 每续一期之前问一遍还要不要续（RenewTarget.StillWanted）：说不用了就停，已续的期数照常返回；没查到按普通失败停下，都不再多买。
// 不设这个回调的和以前一样续满。
func TestRenewOneByOneStillWanted(t *testing.T) {
	start := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		name    string
		stopAt  int // 第几次问的时候说不用了；0 = 一直要续
		failAt  int // 第几次问的时候没查到
		noAsk   bool
		renewed int
	}{
		{name: "没设回调", noAsk: true, renewed: 11},
		{name: "一直要续", renewed: 11},
		{name: "一期都没续就不用了", stopAt: 1, renewed: 0},
		{name: "续了 3 期后不用了", stopAt: 4, renewed: 3},
		{name: "续了 3 期后没查到", failAt: 4, renewed: 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := &simUpstream{due: start, months: 1, calendar: true}
			asked := 0
			target := RenewTarget{Until: start.AddDate(0, 11, 0), LocalFrom: start, Tolerance: RenewToleranceExact}
			if !c.noAsk {
				target.StillWanted = func(context.Context) (string, error) {
					asked++
					if asked == c.failAt {
						return "", errors.New("库连不上（测试）")
					}
					if asked == c.stopAt {
						return "机器已经终止", nil
					}
					return "", nil
				}
			}
			out, err := RenewOneByOne(context.Background(), start, target, MonthsStep(start, 1), u.read, u.renewOne)
			if u.renewed != c.renewed {
				t.Fatalf("应续 %d 期，续了 %d 期", c.renewed, u.renewed)
			}
			if c.failAt > 0 {
				if err == nil || errors.Is(err, ErrNeedsManual) {
					t.Fatalf("没查到应是普通错误（退避重试）：%+v %v", out, err)
				}
				return
			}
			if err != nil || out.Periods != c.renewed || !out.UpstreamAfter.Equal(u.due) || (out.Stopped != "") != (c.stopAt > 0) {
				t.Fatalf("out=%+v err=%v", out, err)
			}
		})
	}
}
