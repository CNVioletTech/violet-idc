package billing_engine

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestHourlyCharge(t *testing.T) {
	cases := []struct{ price, cap, spent, want string }{
		{"0.50", "0", "10.00", "0.5"},     // 无封顶：全价
		{"0.50", "99.00", "0", "0.5"},     // 远未封顶：全价
		{"0.50", "99.00", "98.80", "0.2"}, // 差额不足一小时：只收到封顶线
		{"0.50", "99.00", "99.00", "0"},   // 已封顶：免扣
		{"0.50", "99.00", "120.00", "0"},  // 超封顶（历史数据异常）：免扣不负数
	}
	for _, c := range cases {
		got := hourlyCharge(d(c.price), d(c.cap), d(c.spent))
		if got.String() != c.want {
			t.Errorf("hourlyCharge(%s, cap=%s, spent=%s) = %s, want %s",
				c.price, c.cap, c.spent, got.String(), c.want)
		}
	}
}
