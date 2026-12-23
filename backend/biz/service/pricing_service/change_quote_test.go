package pricing_service

import (
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/billingcycle"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"github.com/shopspring/decimal"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func closeTo(t *testing.T, what string, got decimal.Decimal, want string) {
	t.Helper()
	if got.Sub(dec(want)).Abs().GreaterThan(dec("0.001")) {
		t.Errorf("%s = %s，应为 %s", what, got, want)
	}
}

// 用固定日期算，月底买的机器也不会多算一两天。
func TestPeriodsLeft(t *testing.T) {
	at := func(m, d int) time.Time { return time.Date(2027, time.Month(m), d, 10, 0, 0, 0, time.UTC) }
	inst := func(start, end, expires time.Time) *entity.ServiceInstance {
		return &entity.ServiceInstance{BillingCycle: zeronull.Text("monthly"), CurrentCycleStart: types.ZeroNullJsonTime(start),
			CurrentCycleEnd: types.ZeroNullJsonTime(end), ExpiresAt: types.ZeroNullJsonTime(expires)}
	}
	add := func(t time.Time, n int) time.Time { return billingcycle.Add(t, "monthly", n) }
	jan31 := at(1, 31)
	for _, c := range []struct {
		name string
		si   *entity.ServiceInstance
		now  time.Time
		want string
	}{
		{"一个月用掉十天", inst(at(4, 10), at(5, 10), at(5, 10)), at(4, 20), "0.6667"},
		{"一月底买，当天", inst(jan31, add(jan31, 1), add(jan31, 1)), jan31, "1"},
		{"一月底买，过了一天", inst(jan31, add(jan31, 1), add(jan31, 1)), at(2, 1), "0.9677"}, // 30/31
		{"一月底买，续了十一期，当天", inst(jan31, add(jan31, 1), add(add(jan31, 1), 11)), jan31, "12"},
		{"买十二期用掉三个月", inst(at(1, 1), add(at(1, 1), 12), add(at(1, 1), 12)), at(4, 1), "9.0411"}, // 275/365×12
		{"第一期早过完了，续到年底", inst(at(1, 1), at(2, 1), at(12, 1)), at(5, 1), "7"},
		{"没有周期、没有购买时间的老数据", &entity.ServiceInstance{BillingCycle: "monthly", ExpiresAt: types.ZeroNullJsonTime(at(6, 1))}, at(4, 1), "2"},
		{"迁移来的，周期起点是两年前", inst(at(4, 1).AddDate(-2, 0, 0), at(5, 1), at(5, 1)), at(4, 1), "0.987"},
	} {
		closeTo(t, c.name, periodsLeft(c.si, c.now), c.want)
	}
}

// 从到期日往回数，每一段按自己的折扣算；没有记录的部分不打折。最后 late 期里真按降配价付的，才从降配价补起。
func TestWeigh(t *testing.T) {
	list := []stretch{{12, dec("0.85"), true}, {1, dec("1"), false}, {3, dec("0.95"), true}} // 新的在前
	for _, c := range []struct{ late, left, old, pending string }{
		{"0", "0", "0", "0"},
		{"0", "5", "4.25", "0"},
		{"0", "12", "10.2", "0"},
		{"0", "13.5", "11.675", "0"}, // 10.2 + 1 + 0.5×0.95
		{"0", "18", "16.05", "0"},    // 10.2 + 1 + 2.85 + 2
		{"5", "5", "0", "4.25"},
		{"12", "13", "1", "10.2"},
		{"5", "13", "6.95", "4.25"},  // 7×0.85 + 1
		{"14", "18", "4.9", "11.15"}, // 降配价 12×0.85 + 1×0.95；现价 1 + 2×0.95 + 2
		{"18", "18", "3", "13.05"},   // 中间那一期、没有记录的两期，都不当降配价
		{"20", "10", "0", "8.5"},     // 降配生效的时间已经过了
	} {
		old, pending := weigh(list, dec(c.late), dec(c.left))
		closeTo(t, "late="+c.late+" left="+c.left+" 从现价补起", old, c.old)
		closeTo(t, "late="+c.late+" left="+c.left+" 从降配价补起", pending, c.pending)
	}
	old, pending := weigh(nil, dec("2"), dec("2.5"))
	closeTo(t, "没有续费记录，从现价补起", old, "2.5")
	closeTo(t, "没有续费记录，从降配价补起", pending, "0")
}
