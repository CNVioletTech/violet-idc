// Package specrule 规格组合规则（后台叫「组合规则」，魔方云叫「高级规则」）。
//
// 一条规则 = 「当 When 里的条件全部满足时，Then 里的规格只能 / 不能取哪些值」，
// 例：当 CPU 为 4 核时，内存只能选 4GB、8GB。结构照搬魔方云 V10 的 limit_rule：
//   - When：多个子句，全部满足才算命中（且）；
//   - Then：按规格分组，同一规格的多个子句满足任一即可（或），不同规格都要满足（且）；
//   - 同时命中多条规则时，每条都要满足——等于各条允许范围取交集。
//
// 子句引用规格的方式是「规格 code + 值」，不用选项 id：同步上游时选项整批重建，id 每次都变。
//
// 本包只做纯计算（不碰库），服务端校验、后台保存检查都调它；控制台的
// src/utils/spec-rules.ts 是同语义的 TS 实现，两边跑同一份用例
// （testdata/vectors.json，前端仓库 scripts/spec-rules-vectors.json 是它的拷贝，改了要同步）。
package specrule

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// 子句运算符。
const (
	OpIn    = "in"     // 取值在 Values（或区间）里
	OpNotIn = "not_in" // 取值不在 Values（或区间）里
)

// Clause 一个子句：规格 Code 的取值在不在 Values 里（或 [Min, Max] 闭区间里）。
// Values 非空时按枚举比，否则按区间比；Min / Max 为空表示该侧不限。
type Clause struct {
	Code   string   `json:"code"`
	Op     string   `json:"op"`
	Values []string `json:"values,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
}

// Rule 一条组合规则。When 为空表示无条件生效（「内存只能选 4GB 以上」）。
type Rule struct {
	When []Clause `json:"when"`
	Then []Clause `json:"then"`
	// Ref 来源编号（上游同步的规则记上游规则 id，便于对照上游后台），不参与计算
	Ref string `json:"ref,omitempty"`
}

// Option 规格的一个可选值。
type Option struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Spec 计算用到的规格定义（来自 spec_templates + spec_options）。
// Options 为空的是数值型规格，取值受 Min / Max / Step 约束。
type Spec struct {
	Code     string            `json:"code"`
	Name     string            `json:"name"`
	Unit     string            `json:"unit,omitempty"`
	Options  []Option          `json:"options,omitempty"`
	Min      *float64          `json:"min,omitempty"`
	Max      *float64          `json:"max,omitempty"`
	Step     *float64          `json:"step,omitempty"`
	Default  string            `json:"default,omitempty"`
	Required bool              `json:"required,omitempty"`
	When     map[string]string `json:"when,omitempty"` // 显示条件（spec_templates.depends_on）
	// Free 自由输入（文本之类，或没配选项的下拉），取值不校验，只看必填
	Free bool `json:"free,omitempty"`
}

// Selection 已选配置：规格 code → 取值（统一成字符串，见 Str）。
type Selection map[string]string

// Str 把规格取值统一成字符串：JSON 数字 4 / 4.0 与字符串 "4" 是同一个值。
func Str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case float64:
		return fmtNum(t)
	case float32:
		return fmtNum(float64(t))
	case int:
		return strconv.Itoa(t)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case int64:
		return strconv.FormatInt(t, 10)
	case bool:
		return strconv.FormatBool(t)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// SelectionOf 把下单/询价提交的 specs 转成 Selection（空值当没选）。
func SelectionOf(m map[string]any) Selection {
	out := make(Selection, len(m))
	for k, v := range m {
		if s := Str(v); s != "" {
			out[k] = s
		}
	}
	return out
}

func fmtNum(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func num(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// SameValue 两个取值是否相同：字面相同，或都是数字且数值相等（"4" 与 "4.0"）。
func SameValue(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == b {
		return true
	}
	x, ok1 := num(a)
	y, ok2 := num(b)
	return ok1 && ok2 && x == y
}

// Admits 取值 v 是否满足子句。
func (c Clause) Admits(v string) bool {
	in := false
	if len(c.Values) > 0 {
		for _, x := range c.Values {
			if SameValue(x, v) {
				in = true
				break
			}
		}
	} else if f, ok := num(v); ok {
		in = (c.Min == nil || f >= *c.Min) && (c.Max == nil || f <= *c.Max)
	}
	if c.Op == OpNotIn {
		return !in
	}
	return in
}

// Visible 按显示条件（When）算出哪些规格当前显示。没有条件的规格永远显示。
//
// 条件里的每个键都要等于当前值，按取值比（"1"、"1.0"、" 1 " 是同一个值）。条件引用的规格自己也被隐藏时按没选算，
// 一层一层往下：a 看 b、b 看 c，c 不满足时 a、b 都不显示，不管 sel 里有没有带着它们的值。
func Visible(specs []Spec, sel Selection) map[string]bool {
	return visible(specs, sel, nil)
}

// VisibleOnMachine 已经开好的机器用的 Visible。onMachine 是机器上本来就有的规格：条件引用的那一项机器上根本没有记录时
// （规格模板是后来才加的），判断不了显不显示，机器上有的就当它生效——它确实在用，照算照收；别的规则和 Visible 一样。
func VisibleOnMachine(specs []Spec, sel Selection, onMachine map[string]bool) map[string]bool {
	return visible(specs, sel, onMachine)
}

func visible(specs []Spec, sel Selection, onMachine map[string]bool) map[string]bool {
	out := make(map[string]bool, len(specs))
	for _, sp := range specs {
		out[sp.Code] = true
	}
	matches := func(sp Spec) bool {
		for k, want := range sp.When {
			cur := sel[k]
			if cur == "" && onMachine[sp.Code] {
				continue
			}
			if vis, known := out[k]; cur == "" || (known && !vis) || !SameValue(cur, want) {
				return false
			}
		}
		return true
	}
	// 每一轮只会多隐藏几项、不会再放出来，到不再变化为止
	for changed := true; changed; {
		changed = false
		for _, sp := range specs {
			if out[sp.Code] && !matches(sp) {
				out[sp.Code], changed = false, true
			}
		}
	}
	return out
}

// active 规格 code 当前是否参与计算：选了值，且（是已知规格时）正在显示。
// 不认识的 code（不是规格模板，比如只有计价项的规格）只要选了值就算。
func active(code string, sel Selection, visible map[string]bool) (string, bool) {
	v, has := sel[code]
	if !has || v == "" {
		return "", false
	}
	if vis, known := visible[code]; known && !vis {
		return "", false
	}
	return v, true
}

// Applies 规则是否命中：When 的子句全部满足。条件里引用的规格没选 / 被隐藏时不算满足
// （魔方云同理：带宽条件在流量线路上不计入，整条规则不命中）。
func (r Rule) Applies(sel Selection, visible map[string]bool) bool {
	for _, c := range r.When {
		v, ok := active(c.Code, sel, visible)
		if !ok || !c.Admits(v) {
			return false
		}
	}
	return true
}

// Groups 把 Then 按规格分组（保持首次出现的顺序）：同组子句是「或」的关系。
func (r Rule) Groups() []Group {
	var out []Group
	idx := map[string]int{}
	for _, c := range r.Then {
		if i, ok := idx[c.Code]; ok {
			out[i].Clauses = append(out[i].Clauses, c)
			continue
		}
		idx[c.Code] = len(out)
		out = append(out, Group{Code: c.Code, Clauses: []Clause{c}})
	}
	return out
}

// Group 一条规则对某个规格的限制：满足其中任一子句即可。
type Group struct {
	Code    string
	Clauses []Clause
}

// Admits 取值是否满足这组限制。
func (g Group) Admits(v string) bool {
	for _, c := range g.Clauses {
		if c.Admits(v) {
			return true
		}
	}
	return false
}

// Limit 命中的某条规则对某个规格的限制。
type Limit struct {
	Rule  int // 规则下标
	Group Group
}

// LimitsFor 当前选择下，所有命中规则对规格 code 的限制。规格本身被隐藏时没有限制
// （魔方云的带宽规则在流量线路上不计入，同理）。
func LimitsFor(code string, rules []Rule, sel Selection, visible map[string]bool) []Limit {
	if vis, known := visible[code]; known && !vis {
		return nil
	}
	var out []Limit
	for i, r := range rules {
		if !r.Applies(sel, visible) {
			continue
		}
		for _, g := range r.Groups() {
			if g.Code == code {
				out = append(out, Limit{Rule: i, Group: g})
			}
		}
	}
	return out
}

// Violation 一处违反：第 Rule 条规则要求规格 Code 满足 Group，实际取值是 Value。
type Violation struct {
	Rule  int
	Code  string
	Value string
	Group Group
}

// Check 按当前选择找出所有违反的规则限制。目标规格没选值 / 被隐藏时不检查。
func Check(specs []Spec, rules []Rule, sel Selection) []Violation {
	visible := Visible(specs, sel)
	var out []Violation
	for i, r := range rules {
		if !r.Applies(sel, visible) {
			continue
		}
		for _, g := range r.Groups() {
			v, ok := active(g.Code, sel, visible)
			if !ok {
				continue
			}
			if !g.Admits(v) {
				out = append(out, Violation{Rule: i, Code: g.Code, Value: v, Group: g})
			}
		}
	}
	return out
}

// Touches 违反是否涉及 codes 里的规格（目标规格或命中条件里的规格）。
// 变配只追究本次改动的规格：老实例的配置可能早于规则，改带宽不该因为当初的 CPU/内存组合被拒。
func (v Violation) Touches(rules []Rule, codes map[string]bool) bool {
	if codes[v.Code] {
		return true
	}
	if v.Rule >= 0 && v.Rule < len(rules) {
		for _, c := range rules[v.Rule].When {
			if codes[c.Code] {
				return true
			}
		}
	}
	return false
}
