package plugin

import (
	"errors"
	"testing"
	"time"
)

func TestRenewPeriods(t *testing.T) {
	base := time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)
	month := MonthsStep(base, 1)
	day30 := DurationStep(base, 30*24*time.Hour)
	// 上游和本地续费前的到期对齐（base），本地续到 until
	tg := func(until time.Time) RenewTarget { return RenewTarget{Until: until, LocalFrom: base} }

	// 上游已经不早于本地：不用续
	if n, after, err := RenewPeriods(base, tg(base), month); n != 0 || err != nil || !after.Equal(base) {
		t.Fatalf("上游已够不应续: n=%d after=%v err=%v", n, after, err)
	}
	if n, _, err := RenewPeriods(base.AddDate(0, 2, 0), tg(base), MonthsStep(base.AddDate(0, 2, 0), 1)); n != 0 || err != nil {
		t.Fatalf("上游比本地还晚不应续: n=%d err=%v", n, err)
	}
	// 差 3 个月：续 3 期
	if n, after, err := RenewPeriods(base, tg(base.AddDate(0, 3, 0)), month); n != 3 || err != nil || after.Before(base.AddDate(0, 3, 0)) {
		t.Fatalf("差 3 个月应续 3 期: n=%d after=%v err=%v", n, after, err)
	}
	// 上游按 30 天一期、本地按自然月：差 12 个自然月（365 天）要 13 期（差 5 天超过容差，不让上游先到期）
	if n, _, err := RenewPeriods(base, tg(base.AddDate(1, 0, 0)), day30); n != 13 || err != nil {
		t.Fatalf("30 天一期补 12 个自然月应续 13 期: n=%d err=%v", n, err)
	}
	// 只差一点点（不到容差）算够，不补一整期（复查 N1）
	if n, after, err := RenewPeriods(base, tg(base.Add(time.Hour)), month); n != 0 || err != nil || !after.Equal(base) {
		t.Fatalf("差一小时不应补一期: n=%d after=%v err=%v", n, after, err)
	}
	// 一期的时长不前进（上游给的时长是 0）：转人工，不死循环
	if _, _, err := RenewPeriods(base, tg(base.AddDate(0, 1, 0)), DurationStep(base, 0)); !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("一期时长为 0 应转人工: %v", err)
	}
}

// 上限按时间算（复查 N3）：上游到期最多比本地这次续费前的到期早 12 个月；一次最多续 60 期。
func TestRenewPeriodsCaps(t *testing.T) {
	prev := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC) // 本地这次续费前的到期
	until := prev.AddDate(0, 1, 0)                         // 本地续 1 个月
	tg := RenewTarget{Until: until, LocalFrom: prev}

	// 上游落后本地 12 个月：还能自动续（13 期）
	from := prev.AddDate(0, -12, 0)
	if n, _, err := RenewPeriods(from, tg, MonthsStep(from, 1)); n != 13 || err != nil {
		t.Fatalf("落后正好 12 个月应自动续 13 期: n=%d err=%v", n, err)
	}
	// 落后超过 12 个月：转人工
	from = prev.AddDate(0, -12, -1)
	if _, _, err := RenewPeriods(from, tg, MonthsStep(from, 1)); !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("落后超过 12 个月应转人工: %v", err)
	}
	// 读成 1970 年（单位错）：转人工
	from = time.Unix(1800000, 0)
	if _, _, err := RenewPeriods(from, tg, MonthsStep(from, 1)); !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("到期日读成 1970 年应转人工: %v", err)
	}
	// 本地一次续 5 年（年付续 5 期）、上游按年、对齐：照样自动续（原来「最多 36 个月」会转人工）
	long := RenewTarget{Until: prev.AddDate(5, 0, 0), LocalFrom: prev}
	if n, _, err := RenewPeriods(prev, long, MonthsStep(prev, 12)); n != 5 || err != nil {
		t.Fatalf("本地续 5 年、上游按年应续 5 期: n=%d err=%v", n, err)
	}
	// 本地一次续 5 年、上游按月：正好 60 期，不超
	if n, _, err := RenewPeriods(prev, long, MonthsStep(prev, 1)); n != 60 || err != nil {
		t.Fatalf("上游按月续 5 年应续 60 期: n=%d err=%v", n, err)
	}
	// 本地续 6 年、上游按月：72 期超过一次 60 期，转人工
	if _, _, err := RenewPeriods(prev, RenewTarget{Until: prev.AddDate(6, 0, 0), LocalFrom: prev}, MonthsStep(prev, 1)); !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("一次要续 72 期应转人工: %v", err)
	}
	// 上游按小时、本地续 1 个月：要 700 多期，转人工（不连着下几百张单）
	if _, _, err := RenewPeriods(prev, tg, DurationStep(prev, time.Hour)); !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("上游按小时续 1 个月应转人工: %v", err)
	}
	// 没给 LocalFrom：按 Until 算（最保守）——只容许上游比本地新到期早 12 个月
	if _, _, err := RenewPeriods(prev, RenewTarget{Until: prev.AddDate(2, 0, 0)}, MonthsStep(prev, 12)); !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("没给 LocalFrom 时落后 24 个月应转人工: %v", err)
	}
}

// 容差（复查 N1）：上游比目标早不到 1 天算够；一期很短时容差收到半期。
func TestRenewPeriodsTolerance(t *testing.T) {
	base := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	month := MonthsStep(base, 1)
	for _, c := range []struct {
		name  string
		until time.Time
		at    func(int) time.Time
		want  int
	}{
		{"按月：差 23 小时算够", base.Add(23 * time.Hour), month, 0},
		{"按月：正好差 1 天算够", base.Add(24 * time.Hour), month, 0},
		{"按月：差 1 天零 1 秒要续", base.Add(24*time.Hour + time.Second), month, 1},
		{"按月：续 1 期、上游早 14.5 小时（纯日期按 0 点）只续 1 期", base.AddDate(0, 1, 0).Add(14*time.Hour + 30*time.Minute), month, 1},
		{"按年：续 1 期、上游早 8 小时（时区差）只续 1 期", base.AddDate(1, 0, 0).Add(8 * time.Hour), MonthsStep(base, 12), 1},
		{"按天：差 11 小时算够（容差收到半天）", base.Add(11 * time.Hour), func(n int) time.Time { return base.AddDate(0, 0, n) }, 0},
		{"按天：差 13 小时要续 1 期", base.Add(13 * time.Hour), func(n int) time.Time { return base.AddDate(0, 0, n) }, 1},
		{"按天：续 1 天不会被容差吞掉", base.AddDate(0, 0, 1), func(n int) time.Time { return base.AddDate(0, 0, n) }, 1},
		{"按小时：差 20 分钟算够", base.Add(20 * time.Minute), DurationStep(base, time.Hour), 0},
		{"按小时：续 3 小时续 3 期", base.Add(3 * time.Hour), DurationStep(base, time.Hour), 3},
	} {
		n, after, err := RenewPeriods(base, RenewTarget{Until: c.until, LocalFrom: base}, c.at)
		if err != nil || n != c.want {
			t.Errorf("%s: n=%d err=%v，想要 %d", c.name, n, err, c.want)
			continue
		}
		if n > 0 && after.Before(c.until.Add(-RenewTolerance)) {
			t.Errorf("%s: 续完 %v 还差目标 %v 超过容差", c.name, after, c.until)
		}
	}
}

// 上游到期日远得不合理当成读错（复查 N4）：比本地新到期晚 36 个月以内照常（上游已经够了），超过转人工。
func TestCheckUpstreamDue(t *testing.T) {
	until := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		name   string
		due    time.Time
		manual bool
	}{
		{"早于本地", until.AddDate(0, -1, 0), false},
		{"领先一年（上游年付、本地月付）", until.AddDate(1, 0, 0), false},
		{"领先正好 36 个月", until.AddDate(0, 36, 0), false},
		{"领先 36 个月零 1 天", until.AddDate(0, 36, 1), true},
		{"毫秒当成秒", time.Unix(until.Unix()*1000, 0), true},
		{"9999 年", time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), true},
	} {
		if err := CheckUpstreamDue(c.due, until); errors.Is(err, ErrNeedsManual) != c.manual {
			t.Errorf("%s：转人工=%v，想要 %v（err=%v）", c.name, err != nil, c.manual, err)
		}
	}
}
