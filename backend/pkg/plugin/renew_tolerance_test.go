package plugin

// #100 第 4 项：容差按上游到期时间的精度分两档（RenewTarget.Tolerance）。
// 默认（字符串时间）24 小时；Unix 秒（魔方 V10、老魔方财务）1 小时。

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRenewToleranceExact(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	until := time.Date(2027, 2, 10, 14, 30, 0, 0, cst)
	monthly := func(from time.Time) func(int) time.Time { return MonthsStep(from, 1) }

	for _, c := range []struct {
		name      string
		early     time.Duration // 上游比本地新到期早多少
		tolerance time.Duration
		want      int
	}{
		{"默认 24 小时：早 30 分钟算够", 30 * time.Minute, 0, 0},
		{"默认 24 小时：早 12 小时算够", 12 * time.Hour, 0, 0},
		{"默认 24 小时：早 25 小时要续", 25 * time.Hour, 0, 1},
		{"Unix 秒 1 小时：早 30 分钟算够", 30 * time.Minute, RenewToleranceExact, 0},
		{"Unix 秒 1 小时：早 2 小时要续", 2 * time.Hour, RenewToleranceExact, 1},
		{"Unix 秒 1 小时：早 12 小时要续", 12 * time.Hour, RenewToleranceExact, 1},
	} {
		from := until.Add(-c.early)
		n, _, err := RenewPeriods(from, RenewTarget{Until: until, LocalFrom: until.AddDate(0, -1, 0), Tolerance: c.tolerance}, monthly(from))
		if err != nil || n != c.want {
			t.Errorf("%s：应续 %d 期，得到 %d err=%v", c.name, c.want, n, err)
		}
	}

	// 一期很短时仍收到半期（按小时续的上游，半期 30 分钟比 1 小时小）
	hourly := func(from time.Time) func(int) time.Time { return DurationStep(from, time.Hour) }
	from := until.Add(-45 * time.Minute)
	if n, _, err := RenewPeriods(from, RenewTarget{Until: until, Tolerance: RenewToleranceExact}, hourly(from)); err != nil || n != 1 {
		t.Errorf("按小时续的上游早 45 分钟（超过半期）应续 1 期，得到 %d err=%v", n, err)
	}
}

// 收到 1 小时以后多出来的「需要人工处理」：一期一期续到「估的期数 + 1」，上游每期实际延长的比估算的短，
// 最后还差 1 小时到 1 天——以前算够，现在转待人工。
func TestRenewOneByOneExactNeedsManual(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	from := time.Date(2027, 1, 10, 14, 32, 0, 0, cst) // 上游比本地晚 2 分钟
	until := time.Date(2027, 2, 10, 14, 30, 0, 0, cst)
	run := func(tol time.Duration) (*RenewOutcome, error) {
		due := from
		return RenewOneByOne(context.Background(), from, RenewTarget{Until: until, LocalFrom: from.AddDate(0, -1, 0), Tolerance: tol},
			MonthsStep(from, 1), // 按日历月估：估 1 期，最多续 2 期
			func() (time.Time, error) { return due, nil },
			func() error { due = due.Add(15*24*time.Hour + 10*time.Hour + 59*time.Minute); return nil }) // 上游实际每期只延长约 15.5 天
	}
	if out, err := run(0); err != nil || out.Periods != 2 {
		t.Fatalf("默认 24 小时：续 2 期后还差 2 小时，算够: out=%+v err=%v", out, err)
	}
	if _, err := run(RenewToleranceExact); !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("1 小时容差：续满 2 期还差 2 小时，应转待人工，得到 %v", err)
	}
}
