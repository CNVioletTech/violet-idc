package billing_engine

import "testing"

func TestLateFeeFor(t *testing.T) {
	cases := []struct {
		mode, value, total, want string
	}{
		{"none", "5", "100.00", "0"},
		{"fixed", "5.00", "100.00", "5"},
		{"fixed", "", "100.00", "0"},   // 值缺失不收
		{"fixed", "-3", "100.00", "0"}, // 负值不收
		{"percent", "5", "199.00", "9.95"},
		{"percent", "5", "0.00", "0"},
		{"percent", "abc", "100.00", "0"}, // 非法值不收
	}
	for _, c := range cases {
		s := dunningSettings{LateFeeMode: c.mode, LateFeeValue: c.value}
		got := s.lateFeeFor(c.total)
		if got.String() != c.want {
			t.Errorf("lateFeeFor(mode=%s value=%s total=%s) = %s, want %s",
				c.mode, c.value, c.total, got.String(), c.want)
		}
	}
}
