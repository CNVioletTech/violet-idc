package provisioner

// 第一次同步不多续（复查 N1）。
//
// 本地到期时间带时分（下单时刻 + 周期，比如 2027-01-10 14:30），字符串格式的上游到期日却常常早几个小时：
// 只给日期、上游把到期存成当天 0 点、上游服务器不在东八区而时间不带时区（通用上游；老财务万一给日期字符串时同理。
// 老财务实测给的是 Unix 秒、带时分秒，见 #40）。以前按「宁可多续一期」，只差几个小时也补一整期，每台机器第一次同步
// 都多续一期（年付就是多一年）。现在字符串时间的「够没够」留 1 天的容差（plugin.RenewTolerance）；纯日期按当天 0 点算
// （最早可能停机的时刻），容差是唯一的放宽，上游最坏比本地早停不超过 1 天（复查第三轮 S-A）。Unix 秒没有这些误差，
// 容差 1 小时（plugin.RenewToleranceExact，#100）。
//
// TestReviewFinanceDateOnlyOverRenew 是复查人的复现测试（走 RenewUntil 里同样的三步：解析到期日 →
// 一期多长 → RenewPeriods），断言改成「客户续 1 期，上游只续 1 期」，并补上带时间、Unix 秒两种格式。
// #100 起 Unix 秒按 1 小时容差（plugin.RenewToleranceExact，和 RenewUntil 一样按 financeDueIsUnix 设）：
// 老财务实测是 Unix 秒、带时分秒；万一归到当天 0 点（比本地早 14.5 小时），现在再续一期，不让上游早停。

import (
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestReviewFinanceDateOnlyOverRenew(t *testing.T) {
	localOld := time.Date(2027, 1, 10, 14, 30, 0, 0, cstZone) // 本地原到期（下单时刻 + 周期）
	midnight := time.Date(2027, 1, 10, 0, 0, 0, 0, cstZone)
	formats := []struct {
		name string
		raw  any
		want int
	}{
		{"纯日期", "2027-01-10", 1},
		{"带时间（同一时刻）", "2027-01-10 14:30:00", 1},
		{"带时间（存成当天 0 点）", "2027-01-10 00:00:00", 1},
		{"Unix 秒（数字）", float64(localOld.Unix()), 1},
		{"Unix 秒（字符串）", strconv.FormatInt(localOld.Unix(), 10), 1},
		{"Unix 秒（比本地晚 27 分钟，#40 实测）", float64(localOld.Add(27 * time.Minute).Unix()), 1},
		{"Unix 秒（当天 0 点，比本地早 14.5 小时）", float64(midnight.Unix()), 2},
	}
	for _, c := range []struct {
		cycle  string
		months int
	}{{"monthly", 1}, {"annually", 12}} {
		for _, f := range formats {
			until := localOld.AddDate(0, c.months, 0) // 客户续 1 期后本地新到期
			due, ok := financeDueDate(f.raw, cstZone)
			if !ok {
				t.Fatalf("%s 解析不了: %v", f.name, f.raw)
			}
			target := plugin.RenewTarget{Until: until, LocalFrom: localOld}
			tol := plugin.RenewTolerance
			if financeDueIsUnix(f.raw) {
				target.Tolerance, tol = plugin.RenewToleranceExact, plugin.RenewToleranceExact
			}
			n, after, err := plugin.RenewPeriods(due, target, financeCycleStep(due, c.cycle))
			if err != nil || n != f.want {
				t.Errorf("%s / %s：客户续了 1 期，上游应续 %d 期，被续 %d 期（上游到期 %s，本地新到期 %s）err=%v",
					c.cycle, f.name, f.want, n, due.Format(time.RFC3339), until.Format(time.RFC3339), err)
				continue
			}
			if after.Before(until.Add(-tol)) {
				t.Errorf("%s / %s：续完上游到 %s，比本地新到期 %s 早超过容差", c.cycle, f.name, after, until)
			}
		}
	}
}

// 通用上游：上游服务器在 UTC，expire_at 不带时区按东八区读，会比真实早 8 小时；纯日期按当天结束算。
func TestUpstreamFirstSyncNoExtraPeriod(t *testing.T) {
	localOld := time.Date(2027, 1, 10, 14, 30, 0, 0, cstZone)
	for _, raw := range []string{
		localOld.In(time.UTC).Format("2006-01-02 15:04:05"), // 上游在 UTC：读出来是 06:30（东八区）
		localOld.Format("2006-01-02 15:04:05"),
		localOld.Format(time.RFC3339),
		"2027-01-10",
	} {
		due, ok := upstreamTime(raw, cstZone)
		if !ok {
			t.Fatalf("%q 解析不了", raw)
		}
		for _, months := range []int{1, 3, 12} { // 上游月付 / 季付 / 年付，本地同周期续 1 期
			until := localOld.AddDate(0, months, 0)
			if n, _, err := plugin.RenewPeriods(due, plugin.RenewTarget{Until: until, LocalFrom: localOld}, plugin.MonthsStep(due, months)); err != nil || n != 1 {
				t.Errorf("expire_at=%q、%d 个月一期：续 1 期，上游被续 %d 期 err=%v", raw, months, n, err)
			}
		}
	}
}

// V10：due_time 是 Unix 秒，没有格式和时区问题，容差 1 小时（#100）。续费价目的 duration 按上游当前到期时间的日历算
// （1 月 10 日续一个月 = 31 天，续一年 = 365 天），上游比本地晚开通几分钟，续 1 期正好够，不多续。
func TestV10FirstSyncNoExtraPeriod(t *testing.T) {
	localOld := time.Date(2027, 1, 10, 14, 30, 0, 0, cstZone)
	due, ok := v10DueTime(float64(localOld.Add(2 * time.Minute).Unix())) // 上游比本地晚 2 分钟开通
	if !ok {
		t.Fatal("parse")
	}
	for _, c := range []struct {
		name   string
		months int
	}{{"月付（1 月 10 日起 31 天）", 1}, {"季付", 3}, {"年付（365 天）", 12}} {
		until := localOld.AddDate(0, c.months, 0)
		secs := due.AddDate(0, c.months, 0).Sub(due) // 价目的 duration：按上游当前到期时间的日历算
		target := plugin.RenewTarget{Until: until, LocalFrom: localOld, Tolerance: plugin.RenewToleranceExact}
		if n, _, err := plugin.RenewPeriods(due, target, plugin.DurationStep(due, secs)); err != nil || n != 1 {
			t.Errorf("%s：续 1 期，上游被续 %d 期 err=%v", c.name, n, err)
		}
	}
}

// 只给日期时，本地到期的钟点在一天里哪儿都可能（复查第三轮 S-A 的核对：00:01 / 14:30 / 23:59）：
// 月付、季付、年付第一次同步都只续 1 期。
func TestFinanceDateOnlyAnyClockFirstSync(t *testing.T) {
	for _, clock := range [][2]int{{0, 1}, {14, 30}, {23, 59}} {
		localOld := time.Date(2027, 1, 10, clock[0], clock[1], 0, 0, cstZone)
		due, _ := financeDueDate("2027-01-10", cstZone)
		for _, c := range []struct {
			cycle  string
			months int
		}{{"monthly", 1}, {"quarterly", 3}, {"annually", 12}} {
			until := localOld.AddDate(0, c.months, 0)
			if n, _, err := plugin.RenewPeriods(due, plugin.RenewTarget{Until: until, LocalFrom: localOld}, financeCycleStep(due, c.cycle)); err != nil || n != 1 {
				t.Errorf("本地 %02d:%02d、%s：第一次同步应只续 1 期，得到 %d err=%v", clock[0], clock[1], c.cycle, n, err)
			}
		}
	}
}

// 最坏情况不超过 1 天（复查第三轮 S-A）：上游只给日期 D、实际在 D 当天 0 点就停的话，凡是判成「已经够了」的，
// 本地新到期都不晚于 D 0 点 + 1 天。以前纯日期按当天结束算、再加 1 天容差，会放过晚到 D+1 23:59 的目标
// （复查人的例子：上游 2027-04-30、本地新到期 2027-05-01 14:30，上游早停 38.5 小时）。
func TestDateOnlyWorstCaseWithinOneDay(t *testing.T) {
	d0 := time.Date(2027, 4, 30, 0, 0, 0, 0, cstZone) // 上游最早可能停机的时刻
	due, _ := financeDueDate("2027-04-30", cstZone)
	for until := d0.Add(-24 * time.Hour); until.Before(d0.Add(72 * time.Hour)); until = until.Add(10 * time.Minute) {
		n, _, err := plugin.RenewPeriods(due, plugin.RenewTarget{Until: until, LocalFrom: until.AddDate(0, -1, 0)}, financeCycleStep(due, "monthly"))
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 && until.Sub(d0) > plugin.RenewTolerance {
			t.Fatalf("本地新到期 %s 判成够了，上游若在 %s 停就早停 %s，超过 1 天", until, d0, until.Sub(d0))
		}
	}
	if n, _, _ := plugin.RenewPeriods(due, plugin.RenewTarget{Until: time.Date(2027, 5, 1, 14, 30, 0, 0, cstZone)}, financeCycleStep(due, "monthly")); n != 1 {
		t.Fatalf("复查人的例子（上游 04-30，本地 05-01 14:30）应续 1 期，得到 %d", n)
	}
}
