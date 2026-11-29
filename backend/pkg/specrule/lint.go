package specrule

import (
	"errors"
	"sort"
	"strings"
)

// Issue 后台查看 / 保存规则时的检查结果。
type Issue struct {
	Rule    int    `json:"rule"`  // 规则下标；-1 表示不针对某一条
	Level   string `json:"level"` // error：不能保存 | warn：提示
	Message string `json:"message"`
}

const (
	LevelError = "error"
	LevelWarn  = "warn"
)

// Validate 规则本身的结构检查（不看规格）：至少一条限制，每个子句有规格、
// 运算符合法、给了取值或区间，区间上下限不颠倒。
func Validate(r Rule) error {
	if len(r.Then) == 0 {
		return errors.New("至少要有一条限制")
	}
	check := func(c Clause) error {
		if strings.TrimSpace(c.Code) == "" {
			return errors.New("子句没有选规格")
		}
		if c.Op != OpIn && c.Op != OpNotIn {
			return errors.New("运算符只能是「只能选 / 不能选」（in / not_in）")
		}
		if len(c.Values) == 0 && c.Min == nil && c.Max == nil {
			return errors.New("「" + c.Code + "」没有填取值")
		}
		if c.Min != nil && c.Max != nil && *c.Min > *c.Max {
			return errors.New("「" + c.Code + "」的区间下限大于上限")
		}
		return nil
	}
	for _, c := range r.When {
		if err := check(c); err != nil {
			return err
		}
	}
	for _, c := range r.Then {
		if err := check(c); err != nil {
			return err
		}
	}
	return nil
}

// Lint 全量检查一个商品的规则：结构错误（error）、引用了不存在的规格或档位、
// 默认配置不满足规则、以及「死路组合」——选到某个组合后某个规格一个可选值都不剩（warn）。
// 购买页会把通往死路的选项提前藏起来，所以死路不会让客户下错单，但多半说明规则或档位配漏了。
func Lint(specs []Spec, rules []Rule) []Issue {
	var out []Issue
	for i, r := range rules {
		if err := Validate(r); err != nil {
			out = append(out, Issue{Rule: i, Level: LevelError, Message: err.Error()})
			continue
		}
		for _, c := range r.When {
			out = append(out, refIssues(specs, i, c, true)...)
		}
		for _, c := range r.Then {
			out = append(out, refIssues(specs, i, c, false)...)
		}
	}
	for _, v := range Check(specs, rules, Defaults(specs)) {
		out = append(out, Issue{Rule: v.Rule, Level: LevelWarn,
			Message: "默认配置不满足这条规则：" + ViolationText(specs, rules, v) + "。购买页会自动换成可选的配置，建议调整规格默认值"})
	}
	des, truncated := DeadEnds(specs, rules, 10)
	for _, d := range des {
		out = append(out, Issue{Rule: -1, Level: LevelWarn, Message: d.Text(specs) + "，购买页会隐藏这类组合"})
	}
	if truncated {
		out = append(out, Issue{Rule: -1, Level: LevelWarn, Message: "规则涉及的配置组合太多，只检查了一部分死路组合"})
	}
	return out
}

func refIssues(specs []Spec, i int, c Clause, cond bool) []Issue {
	sp := findSpec(specs, c.Code)
	if sp == nil {
		msg := "限制里的规格「" + c.Code + "」已不存在，这项限制不会生效"
		if cond {
			msg = "条件里的规格「" + c.Code + "」已不存在，这条规则不会生效"
		}
		return []Issue{{Rule: i, Level: LevelWarn, Message: msg}}
	}
	if len(sp.Options) == 0 || len(c.Values) == 0 {
		return nil
	}
	var missing []string
	for _, v := range c.Values {
		found := false
		for _, o := range sp.Options {
			if SameValue(o.Value, v) {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, v)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return []Issue{{Rule: i, Level: LevelWarn,
		Message: "「" + specName(specs, c.Code) + "」已没有 " + strings.Join(missing, "、") + " 这些档位"}}
}

// DeadEnd 一个死路组合：Cond 里这些规格取这些值时，规格 Code 没有可选值。
type DeadEnd struct {
	Cond []Clause // 只含相关的规格（命中规则的条件 + 目标规格自己的显示条件）
	Code string
}

// Text 「当 线路 为 三网9929 且 CPU 为 8核 时，带宽 没有可选值」。
func (d DeadEnd) Text(specs []Spec) string {
	parts := make([]string, 0, len(d.Cond))
	for _, c := range d.Cond {
		parts = append(parts, CondText(specs, c))
	}
	return "当 " + strings.Join(parts, " 且 ") + " 时，" + specName(specs, d.Code) + " 没有可选值"
}

// 枚举组合数上限：再多就只查前这么多个（死路检查只是提示，不值得为它卡住保存）。
const maxCombos = 20000

// DeadEnds 枚举「条件里出现的规格 + 显示条件的父规格」的所有取值组合，其余规格取默认值，
// 找出某个显示中的被限制规格一个候选值都不剩的组合。组合本身就违反规则（不可达）的跳过。
// 最多返回 limit 个；truncated 表示组合太多没查完或结果被截断。
func DeadEnds(specs []Spec, rules []Rule, limit int) (out []DeadEnd, truncated bool) {
	if len(rules) == 0 || len(specs) == 0 {
		return nil, false
	}
	known := map[string]bool{}
	for _, sp := range specs {
		known[sp.Code] = true
	}
	condSet, targetSet := map[string]bool{}, map[string]bool{}
	for _, r := range rules {
		for _, c := range r.When {
			if known[c.Code] {
				condSet[c.Code] = true
			}
		}
		for _, c := range r.Then {
			if known[c.Code] {
				targetSet[c.Code] = true
			}
		}
	}
	if len(targetSet) == 0 {
		return nil, false
	}
	for _, sp := range specs {
		if !targetSet[sp.Code] && !condSet[sp.Code] {
			continue
		}
		for k := range sp.When {
			if known[k] {
				condSet[k] = true
			}
		}
	}
	// 条件规格按规格顺序排，组合的描述才稳定
	var conds []string
	for _, sp := range specs {
		if condSet[sp.Code] {
			conds = append(conds, sp.Code)
		}
	}
	cands := make([][]string, len(conds))
	total := 1
	for i, code := range conds {
		cands[i] = condPoints(*findSpec(specs, code), rules)
		if len(cands[i]) == 0 {
			return nil, false
		}
		total *= len(cands[i])
		if total > maxCombos {
			truncated = true
			total = maxCombos
		}
	}
	base := Defaults(specs)
	seen := map[string]bool{}
	idx := make([]int, len(conds))
	for n := 0; n < total; n++ {
		sel := make(Selection, len(base)+len(conds))
		for k, v := range base {
			sel[k] = v
		}
		for i, code := range conds {
			sel[code] = cands[i][idx[i]]
		}
		if d, ok := deadEndAt(specs, rules, sel, conds, targetSet); ok {
			key := d.Code + "|" + clausesKey(d.Cond)
			if !seen[key] {
				seen[key] = true
				if len(out) >= limit {
					return out, true
				}
				out = append(out, d)
			}
		}
		// 进位
		for i := len(idx) - 1; i >= 0; i-- {
			idx[i]++
			if idx[i] < len(cands[i]) {
				break
			}
			idx[i] = 0
		}
	}
	return out, truncated
}

// deadEndAt 这个选择下有没有被限制的显示中规格一个候选值都不剩。
func deadEndAt(specs []Spec, rules []Rule, sel Selection, conds []string, targets map[string]bool) (DeadEnd, bool) {
	visible := Visible(specs, sel)
	// 组合里的条件规格自己的取值就违反规则 → 购买页根本选不到这个组合
	for _, code := range conds {
		v, ok := active(code, sel, visible)
		if !ok {
			continue
		}
		if !admitsAll(LimitsFor(code, rules, sel, visible), v) {
			return DeadEnd{}, false
		}
	}
	for _, sp := range specs {
		if !targets[sp.Code] || !visible[sp.Code] {
			continue
		}
		limits := LimitsFor(sp.Code, rules, sel, visible)
		if len(limits) == 0 {
			continue
		}
		ok := false
		for _, v := range Candidates(sp, rules) {
			if admitsAll(limits, v) {
				ok = true
				break
			}
		}
		if ok {
			continue
		}
		// 描述只带相关的规格：命中规则的条件 + 目标规格的显示条件
		rel := map[string]bool{}
		for _, l := range limits {
			for _, c := range rules[l.Rule].When {
				rel[c.Code] = true
			}
		}
		for k := range sp.When {
			rel[k] = true
		}
		var cond []Clause
		for _, code := range conds {
			if rel[code] {
				if v, ok := active(code, sel, visible); ok {
					cond = append(cond, Clause{Code: code, Op: OpIn, Values: []string{v}})
				}
			}
		}
		return DeadEnd{Cond: cond, Code: sp.Code}, true
	}
	return DeadEnd{}, false
}

// condPoints 条件规格要枚举的取值：选项型是全部选项；数值型只取关键点
// （两端与各子句端点内外各一格），区间内其余的值与相邻关键点等价。
func condPoints(sp Spec, rules []Rule) []string {
	if len(sp.Options) > 0 {
		return Candidates(sp, rules)
	}
	lo, hi, step := numBounds(sp)
	pts := map[float64]bool{lo: true, hi: true}
	add := func(f float64) {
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

func clausesKey(cs []Clause) string {
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		parts = append(parts, c.Code+"="+strings.Join(c.Values, ","))
	}
	return strings.Join(parts, "&")
}
