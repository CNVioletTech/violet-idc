package selfupdate

import "testing"

// 在线回滚判断「是不是同一个版本线」（代码审查 upgrade-03）：代.功能两段相同才算，读不出版本号的不算。
func TestSameLine(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"2.6.0.1", "2.6.0.0", true},
		{"2.6.1.0", "2.6.0.3", true},
		{"v2.6.0.1", "2.6.0.0", true},
		{"2.7.0.0-rc1", "2.7.0.0", true},
		{"2.6.0.1", "2.5.0.5", false},
		{"2.5.0.3", "2.6.0.1", false},
		{"3.0.0.0", "2.6.0.1", false},
		{"dev", "2.6.0.1", false},
		{"", "2.6.0.1", false},
	} {
		if got := SameLine(tc.a, tc.b); got != tc.want {
			t.Errorf("SameLine(%q, %q) = %v，应为 %v", tc.a, tc.b, got, tc.want)
		}
	}
}
