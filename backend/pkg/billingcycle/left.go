package billingcycle

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Left from 到 to 之间有几个计费周期（带小数），from 不早于 to 时为 0。
//
// 从 to（到期日）往回一期一期数，剩下不满一期的按那一期的实际长度折算：到期日前的每一期长短不一
// （28 天、31 天），而客户付的钱是按期算的。升配补差价用它算「还有几期没用完」。
func Left(from, to time.Time, cycle string) decimal.Decimal {
	if !to.After(from) {
		return decimal.Zero
	}
	// 先按最长的一期粗算跳过大部分，再一期一期数（永久机器的到期日可能在几十年以后）
	n := int(to.Sub(from) / longest(cycle))
	for n > 0 && back(to, cycle, n).Before(from) {
		n--
	}
	for !back(to, cycle, n+1).Before(from) {
		n++
	}
	end, start := back(to, cycle, n), back(to, cycle, n+1)
	return decimal.NewFromInt(int64(n)).Add(decimal.NewFromInt(int64(end.Sub(from))).Div(decimal.NewFromInt(int64(end.Sub(start)))))
}

// Bought from 到 to 是一次买下来的时间时，买了几期。和 Left 的差别只在月底：1 月 31 日买一个月到 3 月 3 日
// （2 月没有 31 日，往后顺延），往回数是 1 期零 3 天，实际只付了 1 期的钱。相差三天以内的按整期算。
func Bought(from, to time.Time, cycle string) decimal.Decimal {
	left := Left(from, to, cycle)
	if _, _, months := length(cycle); months == 0 {
		return left
	}
	n := left.Round(0)
	if gap := back(to, cycle, int(n.IntPart())).Sub(from).Abs(); n.IsPositive() && gap <= 73*time.Hour { // 多 1 小时给夏令时
		return n
	}
	return left
}

// back 从 to 往回 n 期。
func back(to time.Time, cycle string, n int) time.Time {
	if n == 0 {
		return to
	}
	hours, days, months := length(cycle)
	return to.Add(-time.Duration(n*hours)*time.Hour).AddDate(0, -n*months, -n*days)
}

// longest 一期最长有多久。
func longest(cycle string) time.Duration {
	hours, days, months := length(cycle)
	return time.Duration(hours+24*(days+31*months)) * time.Hour
}

// length 一期有多长，和 Add 的分法一致（认不出的写法按月）。
func length(cycle string) (hours, days, months int) {
	c := Normalize(cycle)
	if c == "" {
		c = strings.ToLower(strings.TrimSpace(cycle))
	}
	switch c {
	case "hourly":
		return 1, 0, 0
	case "daily":
		return 0, 1, 0
	case "quarterly":
		return 0, 0, 3
	case "semi_annually":
		return 0, 0, 6
	case "annually":
		return 0, 0, 12
	case "biennially":
		return 0, 0, 24
	case "triennially":
		return 0, 0, 36
	default:
		return 0, 0, 1
	}
}
