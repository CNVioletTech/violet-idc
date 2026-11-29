package specrule

import (
	"strings"
)

// 规则与违反的中文描述：给客户看的报错（「CPU 为 4核 时，内存 只能选 4GB、8GB」）
// 和后台保存检查的提示都用它。控制台 spec-rules.ts 的 describeRule 与这里同一套措辞。

// specName 规格展示名，找不到规格时退回 code。
func specName(specs []Spec, code string) string {
	if sp := findSpec(specs, code); sp != nil && strings.TrimSpace(sp.Name) != "" {
		return sp.Name
	}
	return code
}

// ValueText 取值的展示文本：选项型用选项名（「4核」），数值型带单位（「40GB」）。
func ValueText(specs []Spec, code, v string) string {
	sp := findSpec(specs, code)
	if sp == nil {
		return v
	}
	for _, o := range sp.Options {
		if SameValue(o.Value, v) && strings.TrimSpace(o.Label) != "" {
			return o.Label
		}
	}
	return v + sp.Unit
}

// rangeText 区间的展示文本：「100–200Mbps」「≥ 100Mbps」「≤ 8GB」。
func rangeText(c Clause, unit string) string {
	switch {
	case c.Min != nil && c.Max != nil:
		if *c.Min == *c.Max {
			return fmtNum(*c.Min) + unit
		}
		return fmtNum(*c.Min) + "–" + fmtNum(*c.Max) + unit
	case c.Min != nil:
		return "≥ " + fmtNum(*c.Min) + unit
	case c.Max != nil:
		return "≤ " + fmtNum(*c.Max) + unit
	}
	return "任意值"
}

// valuesText 子句的取值部分：「4核、8核」或「100–200Mbps」。
func valuesText(specs []Spec, c Clause) string {
	if len(c.Values) == 0 {
		unit := ""
		if sp := findSpec(specs, c.Code); sp != nil {
			unit = sp.Unit
		}
		return rangeText(c, unit)
	}
	parts := make([]string, 0, len(c.Values))
	for _, v := range c.Values {
		parts = append(parts, ValueText(specs, c.Code, v))
	}
	return strings.Join(parts, "、")
}

// CondText 条件子句：「CPU 为 4核」「线路 不为 国际BGP」。
func CondText(specs []Spec, c Clause) string {
	verb := " 为 "
	if c.Op == OpNotIn {
		verb = " 不为 "
	}
	return specName(specs, c.Code) + verb + valuesText(specs, c)
}

// WhenText 整条规则的条件：「CPU 为 4核 且 线路 为 国际BGP」。无条件的规则返回空串。
func WhenText(specs []Spec, r Rule) string {
	parts := make([]string, 0, len(r.When))
	for _, c := range r.When {
		parts = append(parts, CondText(specs, c))
	}
	return strings.Join(parts, " 且 ")
}

// GroupText 对一个规格的限制：「内存 只能选 4GB、8GB」。同组多个子句是「或」。
func GroupText(specs []Spec, g Group) string {
	allIn, allOut := true, true
	for _, c := range g.Clauses {
		if c.Op == OpNotIn {
			allIn = false
		} else {
			allOut = false
		}
	}
	name := specName(specs, g.Code)
	vals := make([]string, 0, len(g.Clauses))
	for _, c := range g.Clauses {
		vals = append(vals, valuesText(specs, c))
	}
	switch {
	case allIn:
		return name + " 只能选 " + strings.Join(vals, " 或 ")
	case allOut && len(vals) == 1:
		return name + " 不能选 " + vals[0]
	}
	parts := make([]string, 0, len(g.Clauses))
	for i, c := range g.Clauses {
		verb := "只能选 "
		if c.Op == OpNotIn {
			verb = "不能选 "
		}
		parts = append(parts, verb+vals[i])
	}
	return name + " " + strings.Join(parts, "，或")
}

// RuleText 整条规则：「当 CPU 为 4核 时，内存 只能选 4GB、8GB；带宽 只能选 100Mbps 或 1000Mbps」。
func RuleText(specs []Spec, r Rule) string {
	groups := r.Groups()
	parts := make([]string, 0, len(groups))
	seen := map[string]bool{}
	for _, g := range groups {
		// 按线路拆开的带宽（bw / bw_l58）同名同限制，说一遍就够
		if t := GroupText(specs, g); !seen[t] {
			seen[t] = true
			parts = append(parts, t)
		}
	}
	then := strings.Join(parts, "；")
	if w := WhenText(specs, r); w != "" {
		return "当 " + w + " 时，" + then
	}
	return then
}

// ViolationText 给客户看的一句话：「CPU 为 4核 时，内存 只能选 4GB、8GB（当前选的是 2GB）」。
func ViolationText(specs []Spec, rules []Rule, v Violation) string {
	msg := GroupText(specs, v.Group)
	if v.Rule >= 0 && v.Rule < len(rules) {
		if w := WhenText(specs, rules[v.Rule]); w != "" {
			msg = w + " 时，" + msg
		}
	}
	return msg + "（当前选的是 " + ValueText(specs, v.Code, v.Value) + "）"
}

// ValueIssueText 取值不合法的一句话：「内存 没有 3GB 这一档」。
func ValueIssueText(specs []Spec, is ValueIssue) string {
	name := specName(specs, is.Code)
	sp := findSpec(specs, is.Code)
	unit := ""
	if sp != nil {
		unit = sp.Unit
	}
	switch is.Reason {
	case ReasonMissing:
		return "请选择 " + name
	case ReasonNotOption:
		return name + " 没有 " + is.Value + " 这一档"
	case ReasonNotNumber:
		return name + " 需要填数字"
	case ReasonBelowMin:
		if sp != nil && sp.Min != nil {
			return name + " 最小 " + fmtNum(*sp.Min) + unit
		}
		return name + " 不能小于 0"
	case ReasonAboveMax:
		if sp != nil && sp.Max != nil {
			return name + " 最大 " + fmtNum(*sp.Max) + unit
		}
	case ReasonStep:
		if sp != nil && sp.Step != nil {
			return name + " 需按 " + fmtNum(*sp.Step) + unit + " 递增"
		}
	}
	return name + " 的取值 " + is.Value + " 不可用"
}
