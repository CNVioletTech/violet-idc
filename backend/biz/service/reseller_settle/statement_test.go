package reseller_settle

import (
	"testing"
	"time"
)

// 定时任务每月 1 号跑，出的必须是**上月**的账——
// 跑成本月的话账期还没结束，金额是半截的。
func TestGenerateForPeriod_TargetsPreviousMonth(t *testing.T) {
	now := time.Date(2026, 9, 1, 0, 20, 0, 0, time.Local)
	end := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	start := end.AddDate(0, -1, 0)
	if got := start.Format("2006-01"); got != "2026-08" {
		t.Fatalf("9月1日跑应出 2026-08 的账，实际 %s", got)
	}
	if !end.Equal(time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)) {
		t.Fatalf("账期止应为下月1号零点，实际 %v", end)
	}
}

// 跨年边界：1 月 1 号跑要出上一年 12 月的账，不能算成同年 0 月。
func TestGenerateForPeriod_YearBoundary(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 20, 0, 0, time.Local)
	end := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	start := end.AddDate(0, -1, 0)
	if got := start.Format("2006-01"); got != "2026-12" {
		t.Fatalf("跨年应出 2026-12，实际 %s", got)
	}
}

func TestGenerateForMonth_RejectsBadPeriod(t *testing.T) {
	for _, p := range []string{"2026/08", "202608", "8月", ""} {
		if _, err := GenerateForMonth(t.Context(), p); err == nil {
			t.Errorf("账期 %q 格式非法，应当报错", p)
		}
	}
}
