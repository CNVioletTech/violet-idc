package service_instance_service

import (
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

// 余量和「已经够了」的宽限对得上：按「原到期日 + 余量」去续，不论插件用哪一档宽限、上游一期多长、比本地早到期多少，
// 续完都至少盖过原到期日一天。
func TestHeldRenewMargin(t *testing.T) {
	const day = 24 * time.Hour
	end := time.Date(2026, 3, 1, 9, 30, 0, 0, time.UTC)
	for _, tol := range []time.Duration{plugin.RenewTolerance, plugin.RenewToleranceExact} {
		for _, months := range []int{0, 1, 3, 12, 36} { // 0 = 按天
			for gap := -40 * day; gap <= 5*day; gap += 7 * time.Hour {
				due := end.Add(gap)
				at := plugin.MonthsStep(due, months)
				if months == 0 {
					at = plugin.DurationStep(due, day)
				}
				until := end.Add(heldRenewMargin)
				_, got, err := plugin.RenewPeriods(due, plugin.RenewTarget{Until: until, LocalFrom: end, Tolerance: tol}, at)
				if err != nil || got.Before(end.Add(day)) {
					t.Fatalf("宽限 %v、上游一期 %d 个月、早 %v：续到 %s，应不早于 %s %v", tol, months, -gap, got, end.Add(day), err)
				}
			}
		}
	}
}
