package service_instance_service

import (
	"testing"
	"time"

	"Printf/backend_template/pkg/billingcycle"
)

// 新购开通算到期日（addBillingCycle）和手动续费、续费预览、自动续费用同一个算法 pkg/billingcycle.Add（#116 R11）。
// 以前这里自己一张 switch：迁移来的按天付（daily）方案新购给一个月，迁移写法 semiannually 也只给一个月。
// renewLocalFrom（续费同步上游时，没记下续费前到期时间就按本地周期往回推）也走它，和本地续费延期对得上。
func TestAddBillingCycleSameAsShared(t *testing.T) {
	base := time.Date(2027, 1, 31, 10, 0, 0, 0, time.UTC)
	for _, cycle := range []string{"", "monthly", "quarterly", "semi_annually", "semiannually", "annually", "yearly",
		"biennially", "triennially", "hourly", "daily", "unknown"} {
		for _, n := range []int32{1, 3} {
			got := addBillingCycle(base, cycle, n)
			if want := billingcycle.Add(base, cycle, int(n)); !got.Equal(want) {
				t.Errorf("addBillingCycle(%q, %d) = %s，共用算法是 %s", cycle, n, got.Format(time.DateTime), want.Format(time.DateTime))
			}
		}
	}
	if got := addBillingCycle(base, "daily", 1); !got.Equal(base.AddDate(0, 0, 1)) {
		t.Errorf("按天付新购 1 期应给 1 天，得到 %s", got.Format(time.DateTime))
	}

	until := base.AddDate(0, 6, 0)
	a := renewLocalFrom(nil, until, "semiannually", 1)
	b := renewLocalFrom(nil, until, "semi_annually", 1)
	if !a.Equal(b) || !a.Before(until.AddDate(0, -5, 0)) {
		t.Errorf("半年付两种写法往回推 1 期应一样、约 6 个月：semiannually=%s semi_annually=%s", a.Format(time.DateTime), b.Format(time.DateTime))
	}
	if got := renewLocalFrom(nil, until, "daily", 3); !got.Equal(until.AddDate(0, 0, -3)) {
		t.Errorf("按天付往回推 3 期应是 3 天，得到 %s", got.Format(time.DateTime))
	}
}
