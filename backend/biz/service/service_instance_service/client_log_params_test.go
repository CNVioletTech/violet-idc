package service_instance_service

import (
	"fmt"
	"testing"
)

// 2.6.1 #110：客户端操作记录只给救援行的 params.action（enter / exit），别的键、别的动作一律不给。
func TestClientLogParams(t *testing.T) {
	cases := []struct {
		action string
		params any
		want   string
	}{
		{"rescue", map[string]any{"action": "enter", "temp_pass": "SECRET", "token": "T", "password": "***"}, "map[action:enter]"},
		{"rescue", map[string]any{"action": "exit"}, "map[action:exit]"},
		{"rescue", map[string]any{"action": "drop table"}, "map[]"},
		{"rescue", map[string]any{"action": 1}, "map[]"},
		{"rescue", nil, "map[]"},
		{"rescue", "action=enter", "map[]"},
		{"power.start", map[string]any{"action": "start"}, "map[]"},
		{"customer-note.update", map[string]any{"note": "生产库"}, "map[]"},
		{"snapshots.create", map[string]any{"name": "s1", "description": "x"}, "map[]"},
	}
	for _, tc := range cases {
		got := clientLogParams(tc.action, tc.params)
		if fmt.Sprint(got) != tc.want {
			t.Errorf("clientLogParams(%q, %v) = %v，想要 %s", tc.action, tc.params, got, tc.want)
		}
		if tc.want == "map[]" && got != nil {
			t.Errorf("不放行时应是 nil（JSON 里不出 params），得到 %#v", got)
		}
	}
}
