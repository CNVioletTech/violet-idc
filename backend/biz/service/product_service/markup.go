package product_service

import (
	"fmt"
	"strings"

	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

// Markup 「跟随上游」商品的加价规则。整个商品一条，周期价和所有档位共用。
//
//	fixed   固定加价：每个周期的整机价（默认配置）+ Value（每单加一次，不按部件重复加）
//	percent 比例加价：整机价和每个档位的差价都 × (1 + Value%)
//
// 固定加价只加在整机价上是有意的：档位价是相对默认档的差价，上游一台机器 CPU/内存/盘/带宽
// 四个部件，每个差价都 +10 等于一单加了 40，运营填的时候想的是"每单多赚 10 块"。
//
// Basis 是**在谁身上加**：
//
//	cost     （默认）上游给我们的进货价（已扣客户等级折扣）。Value 不能为负，不然就是亏本卖。
//	standard 上游官网标准价（未计等级折扣）。此时 Value 允许为负——「按官网价九折卖」
//	         写成 percent −10，比自己换算"进货价的多少成"直观，也不会因为上游调等级折扣就跑偏。
//	         渠道拿不到标准价时不许用这个基准（会被 checkMarkupBasis 拦下），不静默回落到进货价。
type Markup struct {
	Type     string `json:"type"`            // fixed | percent
	Value    string `json:"value"`           // fixed 时是金额，percent 时是百分数（30 = 加三成）
	Rounding string `json:"rounding"`        // cent（保留两位，默认）| dime_up（向上到 0.1）| yuan_up（向上到整数）
	Basis    string `json:"basis,omitempty"` // cost（默认，缺省即成本价）| standard（上游官网标准价）
}

// 加价基准。空串按 BasisCost 处理：老数据里的加价规则没有这个字段。
const (
	BasisCost     = "cost"
	BasisStandard = "standard"
)

// EffectiveBasis 实际生效的基准（空 = cost）。落库、出参都用它，别把空串写出去。
func (m Markup) EffectiveBasis() string {
	if m.Basis == BasisStandard {
		return BasisStandard
	}
	return BasisCost
}

// ParseMarkup 从请求/落库的 map 里读规则并校验。空 map 视为不加价。
func ParseMarkup(m map[string]any) (Markup, error) {
	mk := Markup{
		Type:     strings.ToLower(strings.TrimSpace(fmt.Sprint(valueOr(m, "type", "fixed")))),
		Value:    strings.TrimSpace(fmt.Sprint(valueOr(m, "value", "0"))),
		Rounding: strings.ToLower(strings.TrimSpace(fmt.Sprint(valueOr(m, "rounding", "cent")))),
		Basis:    strings.ToLower(strings.TrimSpace(fmt.Sprint(valueOr(m, "basis", BasisCost)))),
	}
	return mk, mk.Validate()
}

func valueOr(m map[string]any, key string, def any) any {
	if m == nil {
		return def
	}
	if v, ok := m[key]; ok && v != nil && fmt.Sprint(v) != "" {
		return v
	}
	return def
}

// Validate 规则本身合不合法。
func (m Markup) Validate() error {
	switch m.Type {
	case "fixed", "percent":
	default:
		return fmt.Errorf("加价方式只能是 fixed（固定加价）或 percent（比例加价）")
	}
	switch m.Basis {
	case "", BasisCost, BasisStandard:
	default:
		return fmt.Errorf("定价基准只能是 cost（成本价）或 standard（上游标准价）")
	}
	v, err := decimal.NewFromString(m.Value)
	if err != nil {
		return fmt.Errorf("加价数值不是数字：%q", m.Value)
	}
	if v.IsNegative() {
		// 按官网标准价定价时负数就是打折（percent −10 = 标准价九折）；按进货价定价时是亏本卖
		if m.EffectiveBasis() != BasisStandard {
			return fmt.Errorf("加价不能是负数")
		}
		if m.Type == "percent" && v.LessThan(decimal.NewFromInt(-100)) {
			return fmt.Errorf("按上游标准价定价时折扣不能低于 −100%%")
		}
	}
	if m.Type == "percent" && v.GreaterThan(decimal.NewFromInt(10000)) {
		return fmt.Errorf("比例加价超出范围")
	}
	switch m.Rounding {
	case "cent", "dime_up", "yuan_up":
	default:
		return fmt.Errorf("取整方式只能是 cent / dime_up / yuan_up")
	}
	return nil
}

// Base 周期整机价（落库为方案基础价）套规则。upstream 由调用方按 Basis 选好是进货价还是标准价。
// 标准价基准下 Value 可以是负的，算出来可能为负——调用方（BuildFollowPlan）负责取 0 并告警。
func (m Markup) Base(upstream string) string {
	p := money.Parse(upstream)
	v, _ := decimal.NewFromString(m.Value)
	switch m.Type {
	case "fixed":
		p = p.Add(v)
	case "percent":
		p = p.Mul(decimal.NewFromInt(100).Add(v)).Div(decimal.NewFromInt(100))
	}
	return m.round(p, 2)
}

// Component 档位差价 / 阶梯单价与固定费套规则。固定加价不进这里（见类型注释）；
// 差价可以是负数（上游把更便宜的档排在默认档后面），比例加价对负数同样等比。
// scale 是保留位数：档位价 2 位，按量单价 4 位。
func (m Markup) Component(upstream string, scale int32) string {
	p := money.Parse(upstream)
	if m.Type == "percent" {
		v, _ := decimal.NewFromString(m.Value)
		p = p.Mul(decimal.NewFromInt(100).Add(v)).Div(decimal.NewFromInt(100))
	}
	return m.round(p, scale)
}

func (m Markup) round(p decimal.Decimal, scale int32) string {
	switch m.Rounding {
	case "dime_up":
		p = p.Mul(decimal.NewFromInt(10)).Ceil().Div(decimal.NewFromInt(10))
	case "yuan_up":
		p = p.Ceil()
	}
	return p.Round(scale).StringFixed(scale)
}

// Map 落库/出参用的形态。
func (m Markup) Map() map[string]any {
	return map[string]any{"type": m.Type, "value": m.Value, "rounding": m.Rounding, "basis": m.EffectiveBasis()}
}
