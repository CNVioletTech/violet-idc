package billingcycle

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestLeft(t *testing.T) {
	d := func(y, m, day int) time.Time { return time.Date(y, time.Month(m), day, 10, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		name     string
		from, to time.Time
		cycle    string
		want     string
	}{
		{"整一个月", d(2027, 1, 22), d(2027, 2, 22), "monthly", "1"},
		{"一期过半按那一期的天数", d(2027, 2, 8), d(2027, 2, 22), "monthly", "0.4516"}, // 14/31
		{"十二个月", d(2027, 1, 22), d(2028, 1, 22), "monthly", "12"},
		{"十一期零三天", d(2027, 2, 19), d(2028, 1, 22), "monthly", "11.0968"},
		{"年付", d(2027, 7, 1), d(2029, 1, 1), "annually", "1.5041"}, // 2027 年还剩 184 天 / 365
		{"季付写法不同", d(2027, 1, 1), d(2027, 7, 1), "quarter", "2"},
		{"半年付的旧写法", d(2027, 1, 1), d(2028, 1, 1), "semiannually", "2"},
		{"按天", d(2027, 1, 1), d(2027, 3, 1), "daily", "59"},
		{"按小时", d(2027, 1, 1), d(2027, 1, 2), "hourly", "24"},
		{"月底不齐也不会数错期", d(2027, 1, 31), d(2027, 3, 31), "monthly", "2"},
		{"认不出的周期按月", d(2027, 1, 1), d(2027, 3, 1), "weird", "2"},
		{"已过期", d(2027, 3, 1), d(2027, 1, 1), "monthly", "0"},
		{"刚好到期", d(2027, 3, 1), d(2027, 3, 1), "monthly", "0"},
		{"几十年以后", d(2027, 1, 1), d(2099, 1, 1), "monthly", "864"},
	} {
		if got := Left(c.from, c.to, c.cycle); got.Sub(decimal.RequireFromString(c.want)).Abs().GreaterThan(decimal.RequireFromString("0.0001")) {
			t.Errorf("%s：Left = %s，应为 %s", c.name, got, c.want)
		}
	}
}

// 和 Add 对得上：往后加 n 期再数回来就是 n 期（日期不落在月底时）。
func TestLeftMatchesAdd(t *testing.T) {
	from := time.Date(2027, 1, 15, 10, 0, 0, 0, time.UTC)
	for _, c := range []string{"hourly", "daily", "monthly", "quarterly", "semi_annually", "annually", "biennially", "triennially", "6m", ""} {
		for _, n := range []int{1, 2, 7, 36} {
			if got := Left(from, Add(from, c, n), c); !got.Equal(decimal.NewFromInt(int64(n))) {
				t.Errorf("%q %d 期数成 %s", c, n, got)
			}
		}
	}
}

func TestBought(t *testing.T) {
	d := func(y, m, day int) time.Time { return time.Date(y, time.Month(m), day, 10, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		name     string
		from, to time.Time
		cycle    string
		want     string
	}{
		{"平常的一个月", d(2027, 4, 10), d(2027, 5, 10), "monthly", "1"},
		{"一月三十一日买一个月", d(2027, 1, 31), Add(d(2027, 1, 31), "monthly", 1), "monthly", "1"},
		{"闰年二月二十九日买一年", d(2028, 2, 29), Add(d(2028, 2, 29), "annually", 1), "annually", "1"},
		{"八月三十一日买六个月", d(2027, 8, 31), Add(d(2027, 8, 31), "monthly", 6), "monthly", "6"},
		{"后台多给了十天", d(2027, 4, 10), d(2027, 5, 20), "monthly", "1.3226"},
		{"年付多给了三十天", d(2027, 1, 1), d(2028, 1, 31), "annually", "1.0822"},
		{"按天的不取整", d(2027, 1, 1), d(2027, 1, 1).Add(36 * time.Hour), "daily", "1.5"},
		{"不满一期", d(2027, 5, 1), d(2027, 5, 10), "monthly", "0.3"},
		{"没有时间", d(2027, 5, 10), d(2027, 5, 10), "monthly", "0"},
	} {
		if got := Bought(c.from, c.to, c.cycle); got.Sub(decimal.RequireFromString(c.want)).Abs().GreaterThan(decimal.RequireFromString("0.0002")) {
			t.Errorf("%s：Bought = %s，应为 %s", c.name, got, c.want)
		}
	}
}

func TestOneOff(t *testing.T) {
	for _, c := range []string{"onetime", "one_time", " OneTime ", "一次性", "free", "免费"} {
		if !OneOff(c) {
			t.Errorf("%q 应算一次性", c)
		}
	}
	for _, c := range []string{"", "monthly", "annually", "triennially", "hourly", "freeze"} {
		if OneOff(c) {
			t.Errorf("%q 不该算一次性", c)
		}
	}
}
