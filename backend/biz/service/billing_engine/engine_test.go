package billing_engine

import (
	"testing"
	"time"
)

func TestAddBillingCycleTime(t *testing.T) {
	base := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"monthly":       time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), // 1/31 + 1mo = 2/31 → Go 规范化为 3/3
		"quarterly":     time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		"semi_annually": time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC),
		"annually":      time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC),
		"unknown":       time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), // 未知回退按月
		// 别名一律以 pkg/billingcycle 的别名表为唯一定义（原 pricing_service.cycleAliases；各处手写的别名表
		// 已经删干净）。库里存量实例的 billing_cycle 有 half_yearly / 6m / 3m / 1y
		// 这些历史写法，认不出就会落进 default 按月延期（半年付只延一个月 = 白收钱）。
		"1m":          time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC),
		"month":       time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC),
		"月":           time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC),
		"3m":          time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		"quarter":     time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		"季度":          time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		"half_yearly": time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC),
		"6m":          time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC),
		"半年":          time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC),
		"1y":          time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC),
		"yearly":      time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC),
		"年":           time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC),
		"Annually":    time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), // 大小写不敏感
		" annually ":  time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), // 前后空白
		"hourly":      time.Date(2026, 1, 31, 1, 0, 0, 0, time.UTC),
		"1h":          time.Date(2026, 1, 31, 1, 0, 0, 0, time.UTC),
		// 方案侧才有的两个周期：没有整型编号，因此不在 NormalizeCycle 的别名表里。
		// 落进 default（+1 月）的话，两年付的客户每月被出一次账。
		"biennially":  time.Date(2028, 1, 31, 0, 0, 0, 0, time.UTC),
		"TRIENNIALLY": time.Date(2029, 1, 31, 0, 0, 0, 0, time.UTC),
	}
	for cycle, want := range cases {
		if got := addBillingCycleTime(base, cycle); !got.Equal(want) {
			t.Errorf("addBillingCycleTime(%s) = %v, want %v", cycle, got, want)
		}
	}
}

func TestNullIfEmpty(t *testing.T) {
	if nullIfEmpty("") != nil {
		t.Error("nullIfEmpty(\"\") should be nil")
	}
	if v := nullIfEmpty("GB"); v == nil || *v != "GB" {
		t.Error("nullIfEmpty(GB) should return pointer to GB")
	}
}
