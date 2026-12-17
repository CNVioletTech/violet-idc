package domain_service

import (
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	types "Printf/backend_template/pkg/postgres/types"
)

func sp(s string) *string { return &s }

func row() *entity.DomainSuffix {
	return &entity.DomainSuffix{Suffix: ".com", Enabled: true, CostRegister: "55.00", CostRenew: "69.00",
		CostTransfer: "65.00", CostRedeem: "180.00", MarkupValue: "0", MinYears: 1, MaxYears: 10}
}

func TestComputePrices_DefaultPercentMarkup(t *testing.T) {
	p := computePrices(row(), Markup{Type: "percent", Value: "20"}, time.Now())
	// 55 × 1.2 = 66.00；69 × 1.2 = 82.80；65 × 1.2 = 78.00；180 × 1.2 = 216.00
	if p.Register != "66.00" || p.Renew != "82.80" || p.Transfer != "78.00" || p.Redeem != "216.00" {
		t.Fatalf("percent markup: %+v", p)
	}
	if p.RegisterOriginal != p.Register || p.PromoActive {
		t.Fatalf("无特惠时原价应等于首年价: %+v", p)
	}
}

func TestComputePrices_RoundUpToCent(t *testing.T) {
	r := row()
	r.CostRegister = "9.99"
	p := computePrices(r, Markup{Type: "percent", Value: "15"}, time.Now())
	// 9.99 × 1.15 = 11.4885 → 向上取整 11.49
	if p.Register != "11.49" {
		t.Fatalf("应向上取整到分，得到 %s", p.Register)
	}
}

func TestComputePrices_SuffixRuleOverridesDefault(t *testing.T) {
	r := row()
	r.MarkupType, r.MarkupValue = "fixed", "10"
	p := computePrices(r, Markup{Type: "percent", Value: "50"}, time.Now())
	if p.Register != "65.00" || p.Renew != "79.00" {
		t.Fatalf("后缀自己的固定加价应优先于默认规则: %+v", p)
	}
}

func TestComputePrices_ManualOverride(t *testing.T) {
	r := row()
	r.PriceRegister, r.PriceRenew = sp("39.9"), sp("88")
	p := computePrices(r, Markup{Type: "percent", Value: "20"}, time.Now())
	if p.Register != "39.90" || p.Renew != "88.00" {
		t.Fatalf("手填价应直接生效: %+v", p)
	}
	if p.Transfer != "78.00" {
		t.Fatalf("没手填的仍按成本加价: %+v", p)
	}
}

func TestComputePrices_Promo(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local)
	r := row()
	r.PromoPrice = sp("9.9")
	r.PromoStart = types.ZeroNullJsonTime(now.Add(-time.Hour))
	r.PromoEnd = types.ZeroNullJsonTime(now.Add(time.Hour))
	p := computePrices(r, Markup{Type: "percent", Value: "20"}, now)
	if !p.PromoActive || p.Register != "9.90" || p.RegisterOriginal != "66.00" || p.PromoEndsAt == "" {
		t.Fatalf("特惠期内首年价应为特惠价: %+v", p)
	}
	// 特惠只管首年：续费价不受影响
	if p.Renew != "82.80" {
		t.Fatalf("特惠不应影响续费价: %+v", p)
	}
	// 特惠结束（结束时刻本身不算特惠期）
	if p2 := computePrices(r, Markup{Type: "percent", Value: "20"}, now.Add(time.Hour)); p2.PromoActive || p2.Register != "66.00" {
		t.Fatalf("特惠结束后应回到原价: %+v", p2)
	}
	// 还没开始
	if p3 := computePrices(r, Markup{Type: "percent", Value: "20"}, now.Add(-2*time.Hour)); p3.PromoActive {
		t.Fatalf("特惠开始前不应生效: %+v", p3)
	}
}

func TestAmountFor(t *testing.T) {
	p := Prices{Register: "9.90", Renew: "82.80", Transfer: "78.00", Redeem: "216.00"}
	cases := []struct {
		action string
		years  int
		want   string
	}{
		{entity.DomainActionRegister, 1, "9.90"},
		{entity.DomainActionRegister, 3, "175.50"}, // 首年 9.90 + 续费 82.80 × 2
		{entity.DomainActionRenew, 2, "165.60"},
		{entity.DomainActionTransfer, 5, "78.00"}, // 转入固定含 1 年
		{entity.DomainActionRedeem, 1, "216.00"},
	}
	for _, c := range cases {
		if got := AmountFor(p, c.action, c.years); got != c.want {
			t.Errorf("%s %d 年 = %s, want %s", c.action, c.years, got, c.want)
		}
	}
}

func TestValidMarkup(t *testing.T) {
	if !validMarkup(Markup{Type: "percent", Value: "20"}, false) || !validMarkup(Markup{Type: "fixed", Value: "5.5"}, false) {
		t.Fatal("合法规则被拒")
	}
	if validMarkup(Markup{Type: "percent", Value: "-1"}, false) || validMarkup(Markup{Type: "x", Value: "1"}, false) ||
		validMarkup(Markup{Type: "", Value: "0"}, false) || !validMarkup(Markup{}, true) {
		t.Fatal("非法规则没拦住")
	}
}

func TestYearsRange(t *testing.T) {
	r := row()
	r.MinYears, r.MaxYears = 2, 5
	if min, max := yearsRange(r, nil); min != 2 || max != 5 {
		t.Fatalf("got %d-%d", min, max)
	}
}
