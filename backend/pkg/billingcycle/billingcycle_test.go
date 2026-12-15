package billingcycle

import (
	"testing"
	"time"
)

// 迁移来的写法（semiannually / daily）、历史别名、没有整型编号的长周期、认不出的写法，各加 1 期 / 3 期（#116 R11）。
func TestAdd(t *testing.T) {
	base := time.Date(2027, 1, 31, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		cycle string
		n     int
		want  time.Time
	}{
		{"monthly", 1, base.AddDate(0, 1, 0)},
		{"", 1, base.AddDate(0, 1, 0)},
		{"quarterly", 3, base.AddDate(0, 9, 0)},
		{"semi_annually", 1, base.AddDate(0, 6, 0)},
		{"semiannually", 1, base.AddDate(0, 6, 0)},
		{" SemiAnnually ", 3, base.AddDate(0, 18, 0)},
		{"half_yearly", 1, base.AddDate(0, 6, 0)},
		{"6m", 1, base.AddDate(0, 6, 0)},
		{"半年", 1, base.AddDate(0, 6, 0)},
		{"annually", 1, base.AddDate(1, 0, 0)},
		{"yearly", 3, base.AddDate(3, 0, 0)},
		{"biennially", 1, base.AddDate(2, 0, 0)},
		{"triennially", 1, base.AddDate(3, 0, 0)},
		{"daily", 1, base.AddDate(0, 0, 1)},
		{"daily", 3, base.AddDate(0, 0, 3)},
		{"hourly", 3, base.Add(3 * time.Hour)},
		{"weird", 1, base.AddDate(0, 1, 0)},
		{"weird", 0, base.AddDate(0, 1, 0)},
	} {
		if got := Add(base, c.cycle, c.n); !got.Equal(c.want) {
			t.Errorf("Add(%q, %d) = %s，想要 %s", c.cycle, c.n, got, c.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{"semiannually": "semi_annually", "6m": "semi_annually", "yearly": "annually", "月": "monthly",
		"daily": "", "biennially": "", "weird": ""} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q，想要 %q", in, got, want)
		}
	}
}
