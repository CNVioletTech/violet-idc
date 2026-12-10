package zone_policy

import (
	"testing"

	"Printf/backend_template/biz/model/entity"
)

func TestResolve(t *testing.T) {
	cases := []struct {
		policy   string
		global   bool
		required bool
		source   string
	}{
		{entity.ZonePolicyInherit, false, false, "global"},
		{entity.ZonePolicyInherit, true, true, "global"},
		{"", true, true, "global"}, // 没有设置行 = 跟随全局
		{entity.ZonePolicyOn, false, true, "zone"},
		{entity.ZonePolicyOff, true, false, "zone"},
	}
	for _, c := range cases {
		got := Resolve(c.policy, c.global)
		if got.Required != c.required || got.Source != c.source {
			t.Errorf("Resolve(%q, %v) = %+v，想要 required=%v source=%s", c.policy, c.global, got, c.required, c.source)
		}
	}
}

func TestIsTrue(t *testing.T) {
	for v, want := range map[string]bool{"true": true, "TRUE": true, " 1 ": true, "on": true, "false": false, "": false, "0": false} {
		if isTrue(v) != want {
			t.Errorf("isTrue(%q) != %v", v, want)
		}
	}
}

// 没有带可用区的订单不查任何东西，直接放行（老站点的绝大多数订单）。
func TestRealNameBlockedWithoutZone(t *testing.T) {
	if RealNameBlocked(nil, 0, 0) { //nolint:staticcheck // zoneID<=0 时不会用到 ctx
		t.Fatal("没有可用区的订单不应被拦")
	}
}
