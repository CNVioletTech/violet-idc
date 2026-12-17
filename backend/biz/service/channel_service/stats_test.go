package channel_service

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func bj(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, Beijing)
	if err != nil {
		panic(err)
	}
	return t
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestNormalizeAndFormat(t *testing.T) {
	cases := map[string]bool{
		"DOUYIN": true, "dy-pl": true, " dy_dm ": true, "ABC": false, "AB CD": false,
		"抖音": false, "A1234567890123456789012345678901": true, "A12345678901234567890123456789012": false,
	}
	for in, want := range cases {
		if got := ValidFormat(Normalize(in)); got != want {
			t.Errorf("ValidFormat(Normalize(%q)) = %v, want %v", in, got, want)
		}
	}
	if Normalize(" dy-pl ") != "DY-PL" {
		t.Fatalf("Normalize 应转大写并去空白")
	}
}

func TestOrderNet(t *testing.T) {
	cases := []struct{ paid, gift, refunded, want string }{
		{"100", "0", "0", "100.00"},      // 网关 / 现金余额全额
		{"100", "30", "0", "70.00"},      // 30 元赠送余额不算
		{"100", "0", "40", "60.00"},      // 部分退款按比例冲减
		{"100", "30", "50", "35.00"},     // 两者叠加：70 × (1 − 50/100)
		{"100", "0", "100", "0.00"},      // 全额退款
		{"100", "100", "0", "0.00"},      // 全用赠送余额
		{"0", "0", "0", "0.00"},          // 0 元单
		{"33.33", "0", "11.11", "22.22"}, // 分位
		{"100", "0", "120", "0.00"},      // 退款超过实付（不该发生）也不出负数
	}
	for _, c := range cases {
		got := orderNet(dec(c.paid), dec(c.gift), dec(c.refunded))
		if !got.Equal(dec(c.want)) {
			t.Errorf("orderNet(%s,%s,%s) = %s, want %s", c.paid, c.gift, c.refunded, got, c.want)
		}
	}
}

func TestParseRange(t *testing.T) {
	now := bj("2026-11-24 10:00")
	from, to, ok := ParseRange("", "", now)
	if !ok || dayKey(from) != "2026-10-26" || dayKey(to) != "2026-11-24" {
		t.Fatalf("默认最近 30 天: %s ~ %s ok=%v", dayKey(from), dayKey(to), ok)
	}
	if _, _, ok := ParseRange("2026-08-27", "2026-11-24", now); !ok {
		t.Fatal("含首尾正好 90 天应通过")
	}
	if _, _, ok := ParseRange("2026-08-26", "2026-11-24", now); ok {
		t.Fatal("91 天应拒绝")
	}
	if _, _, ok := ParseRange("2026-11-25", "2026-11-24", now); ok {
		t.Fatal("from 晚于 to 应拒绝")
	}
	if _, _, ok := ParseRange("2026/11/01", "2026-11-24", now); ok {
		t.Fatal("格式不对应拒绝")
	}
	from, to, ok = ParseRange("2026-11-20", "", now)
	if !ok || dayKey(from) != "2026-11-20" || dayKey(to) != "2026-11-24" {
		t.Fatalf("只传 from：to 补到今天为止: %s ~ %s", dayKey(from), dayKey(to))
	}
}

// 口径：totals 按人群（区间内绑码的租户，订单算到此刻）；daily 按事件日（订单按支付日，覆盖所有绑码租户）。
func TestAggregate(t *testing.T) {
	bindings := []bindingRow{
		{TenantID: 1, BoundAt: bj("2026-11-01 23:30")}, // 区间内（北京时间 11-01）
		{TenantID: 2, BoundAt: bj("2026-11-03 09:00")}, // 区间内
		{TenantID: 3, BoundAt: bj("2026-10-20 12:00")}, // 区间外绑定
		{TenantID: 4, BoundAt: bj("2026-11-02 08:00")}, // 区间内，没下单
	}
	orders := []orderRow{
		{TenantID: 1, PaidAt: bj("2026-11-02 10:00"), Net: dec("100")},
		{TenantID: 1, PaidAt: bj("2026-12-15 10:00"), Net: dec("50")},  // 区间后支付：进 totals，不进 daily
		{TenantID: 2, PaidAt: bj("2026-11-03 09:30"), Net: dec("0")},   // 全额退款（Net=0）：不计
		{TenantID: 3, PaidAt: bj("2026-11-02 11:00"), Net: dec("30")},  // 区间外绑定：进 daily 不进 totals
		{TenantID: 3, PaidAt: bj("2026-10-19 11:00"), Net: dec("999")}, // 绑定前的单：不计（防御）
		{TenantID: 9, PaidAt: bj("2026-11-02 11:00"), Net: dec("77")},  // 没绑码的租户：不计
	}
	tot, daily := aggregate(bindings, orders, bj("2026-11-01 00:00"), bj("2026-11-03 00:00"))

	if tot.Bound != 3 || tot.PaidTenants != 1 || tot.Orders != 2 || tot.Amount != "150.00" {
		t.Fatalf("totals = %+v", tot)
	}
	want := []Day{
		{Date: "2026-11-01", Bound: 1, Orders: 0, Amount: "0.00"},
		{Date: "2026-11-02", Bound: 1, Orders: 2, Amount: "130.00"},
		{Date: "2026-11-03", Bound: 1, Orders: 0, Amount: "0.00"},
	}
	if len(daily) != len(want) {
		t.Fatalf("daily 长度 %d", len(daily))
	}
	for i := range want {
		if daily[i] != want[i] {
			t.Errorf("daily[%d] = %+v, want %+v", i, daily[i], want[i])
		}
	}

	all, _ := aggregateAll(bindings, orders)
	if all.Bound != 4 || all.PaidTenants != 2 || all.Orders != 3 || all.Amount != "180.00" {
		t.Fatalf("all-time = %+v", all)
	}
}

func TestCouponWindow(t *testing.T) {
	now := bj("2026-11-24 10:00")
	d := int32(7)
	past := bj("2026-01-01 00:00")
	later := bj("2026-11-26 00:00")

	from, to := couponWindow(now, &d, &past, nil)
	if !from.Equal(now) || !to.Equal(now.AddDate(0, 0, 7)) {
		t.Fatalf("领取后 7 天应从现在算起: %v ~ %v", from, to)
	}
	_, to = couponWindow(now, &d, nil, &later)
	if !to.Equal(later) {
		t.Fatalf("模板固定失效时间更早时取更早的: %v", to)
	}
	_, to = couponWindow(now, nil, nil, nil)
	if !to.Equal(now.AddDate(10, 0, 0)) {
		t.Fatalf("不限期 = 10 年: %v", to)
	}
}
