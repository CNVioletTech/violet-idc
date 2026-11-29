package currency

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"usd": "USD", " hkd ": "HKD", "": "CNY", "CNY": "CNY",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Fatalf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsBase(t *testing.T) {
	if !IsBase("cny") || !IsBase("") {
		t.Fatal("CNY 与空串都应视为本位币")
	}
	if IsBase("USD") {
		t.Fatal("USD 不是本位币")
	}
}

// 本位币不查库：没有数据库连接也必须能折算，
// 否则单币种部署会因为「没录汇率」而下不了单。
func TestToBase_BaseCurrencyNeedsNoDB(t *testing.T) {
	cny, rate, err := ToBase(nil, nil, "99.9", "CNY")
	if err != nil {
		t.Fatalf("本位币折算不该报错: %v", err)
	}
	if cny != "99.90" || rate != "1" {
		t.Fatalf("got cny=%q rate=%q", cny, rate)
	}
}

func TestToBase_UnknownCurrencyWithoutDB(t *testing.T) {
	if _, _, err := ToBase(nil, nil, "10", "USD"); err == nil {
		t.Fatal("没有汇率来源时应当报错，而不是当成 1:1")
	}
}

// 订单重算必须用下单时锁定的汇率，不能受当前汇率影响。
func TestConvertAt(t *testing.T) {
	if got := ConvertAt("10", "7.25"); got != "72.50" {
		t.Fatalf("ConvertAt = %q, want 72.50", got)
	}
	// 汇率缺失/非法时退化为原值，不能静默乘 0 把订单金额抹成 0
	if got := ConvertAt("10", ""); got != "10.00" {
		t.Fatalf("空汇率应退化为原值，got %q", got)
	}
	if got := ConvertAt("10", "0"); got != "10.00" {
		t.Fatalf("零汇率应退化为原值，got %q", got)
	}
}

// 本位币可换：Normalize/IsBase 跟着走；Convert 按两边汇率换算
func TestBaseSwitchAndConvert(t *testing.T) {
	old := Base()
	defer SetBaseCode(old)
	SetBaseCode("usd")
	if Base() != "USD" || !IsBase("usd") || Normalize("") != "USD" || IsBase("CNY") {
		t.Fatalf("base switch: %s", Base())
	}
	if got, err := Convert(nil, nil, "12.34", "USD", "usd"); err != nil || got != "12.34" {
		t.Errorf("同币种应原样: %s %v", got, err)
	}
}

// 插件建单时回报的网关实收要与应收对得上（2026-09-10 审计 #4）：回调按这个值核金额，
// 少报一个 0.01 就能整笔入账。
func TestVerifyCharged(t *testing.T) {
	old := Base()
	defer SetBaseCode(old)
	SetBaseCode("CNY")
	setTestRates(map[string]decimal.Decimal{"USD": decimal.RequireFromString("7.2")},
		map[string]Info{"USD": {Code: "USD", Decimals: 2, Enabled: true}, "JPY": {Code: "JPY", Decimals: 0, Enabled: true}})
	defer Invalidate()

	cases := []struct {
		name, amt, cur string
		ok             bool
	}{
		{"同币种如实", "200.00", "CNY", true},
		{"同币种少报", "0.01", "CNY", false},
		{"换币如实（200/7.2=27.78）", "27.78", "USD", true},
		{"换币在 2% 浮动内", "27.50", "USD", true},
		{"换币少报", "0.01", "USD", false},
		{"换币多报超出浮动", "40.00", "USD", false},
		{"币种没录汇率", "3000", "JPY", false},
		{"金额非法", "abc", "USD", false},
		{"金额为 0", "0", "USD", false},
		{"金额为负", "-27.78", "USD", false},
	}
	for _, c := range cases {
		cur, amt, err := VerifyCharged(context.Background(), nil, c.amt, c.cur, "200", "200", "CNY")
		if c.ok != (err == nil) {
			t.Errorf("%s：VerifyCharged(%s %s) err=%v，期望通过=%v", c.name, c.amt, c.cur, err, c.ok)
			continue
		}
		if c.ok && (cur != Normalize(c.cur) || money.Cmp(amt, c.amt) != 0) {
			t.Errorf("%s：返回 %s %s，期望 %s %s", c.name, cur, amt, Normalize(c.cur), c.amt)
		}
	}
}

// 本位币换成美元后运营把 CNY 停掉很常见，支付宝照样按人民币收：核对不能因为「未启用」拒单。
func TestVerifyCharged_GatewayCurrencyDisabled(t *testing.T) {
	old := Base()
	defer SetBaseCode(old)
	SetBaseCode("USD")
	setTestRates(map[string]decimal.Decimal{"CNY": decimal.RequireFromString("0.1389")},
		map[string]Info{"CNY": {Code: "CNY", Decimals: 2, Enabled: false}})
	defer Invalidate()

	// 充值 200 USD，网关按人民币收 200/0.1389 ≈ 1439.88
	if _, _, err := VerifyCharged(context.Background(), nil, "1439.88", "CNY", "200", "200", "USD"); err != nil {
		t.Fatalf("停用的网关币种也该能核对: %v", err)
	}
	if _, _, err := VerifyCharged(context.Background(), nil, "0.01", "CNY", "200", "200", "USD"); err == nil {
		t.Fatal("少报的人民币金额应被拒绝")
	}
}

// setTestRates 直接灌缓存，免得单测连库；本位币汇率恒为 1。
func setTestRates(rates map[string]decimal.Decimal, infos map[string]Info) {
	e := &cacheEntry{rates: map[string]decimal.Decimal{Base(): decimal.NewFromInt(1)}, infos: infos, expireAt: time.Now().Add(time.Minute)}
	for k, v := range rates {
		e.rates[k] = v
	}
	cacheMu.Lock()
	cached = e
	cacheMu.Unlock()
}
