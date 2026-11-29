package specrule

import (
	"math"
	"sort"
)

// 取值不合法的原因。
const (
	ReasonMissing   = "missing"    // 必填规格没选
	ReasonNotOption = "not_option" // 不是该规格的可选项
	ReasonNotNumber = "not_number" // 数值型规格给了非数字
	ReasonBelowMin  = "below_min"
	ReasonAboveMax  = "above_max"
	ReasonStep      = "step" // 不在步长刻度上
)

// ValueIssue 一处规格取值不合法。
type ValueIssue struct {
	Code   string
	Value  string
	Reason string
}

// CheckValues 校验显示中的规格的取值本身：选项型必须是可选项，数值型要在
// [Min, Max] 内且落在步长刻度上，必填项不能空。only 非空时只查这些规格（变配只查改了的）。
// 不是规格模板的键（只有计价项的规格、os、插件的客户参数）不在这里管。
func CheckValues(specs []Spec, sel Selection, only map[string]bool) []ValueIssue {
	visible := Visible(specs, sel)
	var out []ValueIssue
	for _, sp := range specs {
		if !visible[sp.Code] || (only != nil && !only[sp.Code]) {
			continue
		}
		v, has := sel[sp.Code]
		if !has || v == "" {
			if sp.Required {
				out = append(out, ValueIssue{Code: sp.Code, Reason: ReasonMissing})
			}
			continue
		}
		if r := valueReason(sp, v); r != "" {
			out = append(out, ValueIssue{Code: sp.Code, Value: v, Reason: r})
		}
	}
	return out
}

func valueReason(sp Spec, v string) string {
	if sp.Free {
		return ""
	}
	if len(sp.Options) > 0 {
		for _, o := range sp.Options {
			if SameValue(o.Value, v) {
				return ""
			}
		}
		return ReasonNotOption
	}
	f, ok := num(v)
	if !ok {
		return ReasonNotNumber
	}
	if sp.Min != nil && f < *sp.Min-1e-9 {
		return ReasonBelowMin
	}
	if sp.Min == nil && f < 0 {
		return ReasonBelowMin
	}
	// 上限 0 = 没配（购买页同样按「没配」处理）
	if sp.Max != nil && *sp.Max > 0 && f > *sp.Max+1e-9 {
		return ReasonAboveMax
	}
	if sp.Step != nil && *sp.Step > 0 {
		// 刻度从下限起算；也认从 0 起算的整倍数——下限 1、步长 10 的商品，
		// 购买页数字框点出来的是 10/20/30，这些历来能下单，不能因为补校验就拒掉。
		base := 0.0
		if sp.Min != nil {
			base = *sp.Min
		}
		if !onStep(f, base, *sp.Step) && !onStep(f, 0, *sp.Step) {
			return ReasonStep
		}
	}
	return ""
}

func onStep(v, base, step float64) bool {
	q := (v - base) / step
	return math.Abs(q-math.Round(q)) < 1e-6
}

// 数值型规格最多按刻度展开这么多个候选值；再多就只取关键点（边界与各子句的端点）。
const maxGrid = 5000

// Candidates 规格所有可能的取值：选项型是全部选项，数值型按 [下限, 上限] 与步长展开
// （刻度太密时退成关键点）。没配下限按 1、没配上限按购买页的兜底上限算，与控制台一致。
func Candidates(sp Spec, rules []Rule) []string {
	if len(sp.Options) > 0 {
		out := make([]string, 0, len(sp.Options))
		for _, o := range sp.Options {
			out = append(out, o.Value)
		}
		return out
	}
	lo, hi, step := numBounds(sp)
	if (hi-lo)/step+1 <= maxGrid {
		var out []string
		for i := 0; ; i++ {
			v := lo + float64(i)*step
			if v > hi+1e-9 {
				break
			}
			out = append(out, fmtNum(roundTo(v, step)))
		}
		return out
	}
	// 关键点：两端 + 各子句区间端点及其外侧一格 + 枚举值，限制在 [lo, hi] 内并对齐刻度
	pts := map[float64]bool{lo: true, hi: true}
	add := func(f float64) {
		if f < lo || f > hi {
			return
		}
		f = lo + math.Round((f-lo)/step)*step
		if f >= lo && f <= hi {
			pts[roundTo(f, step)] = true
		}
	}
	for _, r := range rules {
		for _, c := range append(append([]Clause{}, r.When...), r.Then...) {
			if c.Code != sp.Code {
				continue
			}
			if c.Min != nil {
				add(*c.Min)
				add(*c.Min - step)
			}
			if c.Max != nil {
				add(*c.Max)
				add(*c.Max + step)
			}
			for _, x := range c.Values {
				if f, ok := num(x); ok {
					add(f)
					add(f - step)
					add(f + step)
				}
			}
		}
	}
	keys := make([]float64, 0, len(pts))
	for f := range pts {
		keys = append(keys, f)
	}
	sort.Float64s(keys)
	out := make([]string, 0, len(keys))
	for _, f := range keys {
		out = append(out, fmtNum(f))
	}
	return out
}

// numBounds 数值型规格的 [下限, 上限] 与步长，口径同控制台购买页
// （下限没配按 1，上限没配按 9999，步长没配按 1）。
func numBounds(sp Spec) (lo, hi, step float64) {
	lo, hi, step = 1, 9999, 1
	if sp.Min != nil {
		lo = *sp.Min
	}
	if sp.Max != nil && *sp.Max > 0 {
		hi = *sp.Max
	}
	if sp.Step != nil && *sp.Step > 0 {
		step = *sp.Step
	}
	if hi < lo {
		hi = lo
	}
	return lo, hi, step
}

// roundTo 消掉浮点累加误差（0.1 步长加十次不是 1）。
func roundTo(v, step float64) float64 {
	d := 0
	for s := step; s != math.Trunc(s) && d < 6; s *= 10 {
		d++
	}
	p := math.Pow(10, float64(d))
	return math.Round(v*p) / p
}

// AllowedValues 当前选择下规格 code 还能取哪些值（按 Candidates 的顺序）。
// 规格被隐藏或没有规则限制它时，就是全部候选值。
func AllowedValues(specs []Spec, rules []Rule, sel Selection, code string) []string {
	sp := findSpec(specs, code)
	if sp == nil {
		return nil
	}
	visible := Visible(specs, sel)
	limits := LimitsFor(code, rules, sel, visible)
	cands := Candidates(*sp, rules)
	if len(limits) == 0 {
		return cands
	}
	out := cands[:0:0]
	for _, v := range cands {
		if admitsAll(limits, v) {
			out = append(out, v)
		}
	}
	return out
}

func admitsAll(limits []Limit, v string) bool {
	for _, l := range limits {
		if !l.Group.Admits(v) {
			return false
		}
	}
	return true
}

// Defaults 规格的默认选择：默认值（是可选项时）→ 第一个选项 → 数值下限，与购买页 initSpecs 一致。
func Defaults(specs []Spec) Selection {
	sel := Selection{}
	for _, sp := range specs {
		if len(sp.Options) > 0 {
			v := sp.Options[0].Value
			for _, o := range sp.Options {
				if sp.Default != "" && SameValue(o.Value, sp.Default) {
					v = o.Value
					break
				}
			}
			sel[sp.Code] = v
			continue
		}
		if _, ok := num(sp.Default); ok {
			sel[sp.Code] = Str(sp.Default)
			continue
		}
		lo, _, _ := numBounds(sp)
		sel[sp.Code] = fmtNum(lo)
	}
	return sel
}

func findSpec(specs []Spec, code string) *Spec {
	for i := range specs {
		if specs[i].Code == code {
			return &specs[i]
		}
	}
	return nil
}
