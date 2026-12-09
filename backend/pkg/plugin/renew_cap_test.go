package plugin

// 期数上限单位不一致误伤正常续费（复查 N3）。
//
// 原来的上限是「上游期数 ≤ 本地期数 + 12」，另有「从上游到期日起最多 36 个月」：上游周期和本地周期
// 不一样长时（上游固定按月，本地卖年付 / 两年付），下面几种正常续费都会被判成超上限、转人工，上游不续。
// 现在按时间算：上游到期最多比本地这次续费前的到期早 12 个月（RenewLagMonthsMax），一次最多 60 期。
//
// TestReviewRenewCapUnitMismatch 是复查人的复现测试，断言改成「都能自动续，期数正确」。

import (
	"errors"
	"testing"
	"time"
)

func TestReviewRenewCapUnitMismatch(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	from := time.Date(2027, 1, 10, 14, 30, 0, 0, loc) // 上游到期 = 本地原到期（对齐）
	cases := []struct {
		name     string
		up       time.Time // 上游到期
		until    time.Time // 本地新到期
		upMonths int
		want     int
	}{
		{"本地年付续 2 期，上游按月", from, from.AddDate(0, 24, 0), 1, 24},
		{"本地两年付续 1 期，上游按月", from, from.AddDate(0, 24, 0), 1, 24},
		{"本地年付续 1 期，上游按月，上游落后 2 个月", from.AddDate(0, -2, 0), from.AddDate(0, 12, 0), 1, 14},
		{"本地年付续 4 期，上游按年", from, from.AddDate(0, 48, 0), 12, 4},
		{"本地三年付续 1 期，上游按月", from, from.AddDate(0, 36, 0), 1, 36},
	}
	for _, c := range cases {
		n, _, err := RenewPeriods(c.up, RenewTarget{Until: c.until, LocalFrom: from}, MonthsStep(c.up, c.upMonths))
		if errors.Is(err, ErrNeedsManual) {
			t.Errorf("%s 是正常续费，却被上限转待人工: %v", c.name, err)
			continue
		}
		if err != nil || n != c.want {
			t.Errorf("%s：应续 %d 期，得到 %d err=%v", c.name, c.want, n, err)
		}
	}
}
