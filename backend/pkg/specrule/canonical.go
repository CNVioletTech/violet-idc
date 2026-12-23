package specrule

import (
	"math"
	"strconv"
	"strings"
)

// 规格取值的规范写法。
//
// 校验（CheckValues）对数字留了一点误差，也认 "64.0"、"6.4e1" 这些写法；计价和开通各有各的读法，
// 同一个值在三处可能读成三个数。所以校验通过以后先统一成一种写法，再拿去计价、落快照、发给上游。

// maxDecimals 规范写法最多保留的小数位数，与金额运算（pkg/money.MaxScale）一致。
const maxDecimals = 8

// maxNumber 规格数量的上限，再大就不是正常的配置了，也超出了计价能精确表示的范围。
const maxNumber = 1e15

// Canonical 把规格 sp 的取值 v 统一成规范写法：
//   - 选项型：换成选项里登记的那种写法（"4.0" 选中的是 "4" 这一档就写 "4"），真有 0.5 这样的档位照样保留；
//   - 数值型：落到步长刻度上，去掉多余的小数和指数写法；没配步长的保留至多 8 位小数；
//   - 自由输入：原样返回。
//
// ok=false 表示这个写法认不出来（不是可选项、不是数字、大得离谱）。取值合不合法仍由 CheckValues 管。
func Canonical(sp Spec, v string) (string, bool) {
	if sp.Free {
		return v, true
	}
	v = strings.TrimSpace(v)
	if len(sp.Options) > 0 {
		for _, o := range sp.Options {
			if o.Value == v {
				return o.Value, true
			}
		}
		for _, o := range sp.Options {
			if SameValue(o.Value, v) {
				return o.Value, true
			}
		}
		return "", false
	}
	f, ok := num(v)
	if !ok || math.Abs(f) >= maxNumber {
		return "", false
	}
	return fmtNum(snap(sp, f)), true
}

// PlainNumber 没有规格模板可参照、但要按数量计价的取值：必须是一个不为负的数，写成普通小数。
func PlainNumber(v string) (string, bool) {
	f, ok := num(v)
	if !ok || f < 0 || f >= maxNumber {
		return "", false
	}
	return fmtNum(roundDecimals(f, maxDecimals)), true
}

// LeadingValue 迁移来的旧写法（「2核」「100M」）是多少：开头是个数、后面没有别的数，而且这个数是规格 code 现在选得到的。
// 只用来估价，不改机器上的写法。单位对不上的（内存按 G 卖、写的是 2048M）多半超出能选的范围，不当真。
func LeadingValue(specs []Spec, code, v string) (string, bool) {
	sp := findSpec(specs, code)
	if sp == nil || sp.Free {
		return "", false
	}
	v = strings.TrimSpace(v)
	end := strings.IndexFunc(v, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if end < 0 {
		end = len(v)
	}
	if end == 0 || strings.ContainsAny(v[end:], "0123456789") || valueReason(*sp, v[:end]) != "" {
		return "", false
	}
	return Canonical(*sp, v[:end])
}

// snap 把数值落到 sp 的刻度上（刻度的认法与 valueReason 相同），再收进上下限的误差范围。
// 本来就不在刻度上的不动，留给 CheckValues 去报。
func snap(sp Spec, f float64) float64 {
	out := roundDecimals(f, maxDecimals)
	if sp.Step != nil && *sp.Step > 0 {
		step, bases := *sp.Step, []float64{0}
		if sp.Min != nil {
			bases = []float64{*sp.Min, 0}
		}
		for _, base := range bases {
			if onStep(f, base, step) {
				out = roundDecimals(base+math.Round((f-base)/step)*step, max(decimals(base), decimals(step)))
				break
			}
		}
	}
	if sp.Min != nil && out < *sp.Min && *sp.Min-out < 1e-6 {
		out = *sp.Min
	}
	if sp.Max != nil && *sp.Max > 0 && out > *sp.Max && out-*sp.Max < 1e-6 {
		out = *sp.Max
	}
	return out
}

func roundDecimals(f float64, d int) float64 {
	out, err := strconv.ParseFloat(strconv.FormatFloat(f, 'f', d, 64), 64)
	if err != nil {
		return f
	}
	return out
}

func decimals(f float64) int {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	i := strings.IndexByte(s, '.')
	if i < 0 {
		return 0
	}
	return min(len(s)-i-1, maxDecimals)
}

// WithCanonical 把规范写法 canon 放回提交值 orig 的位置，尽量不改变 JSON 类型：
// 客户提交数字的仍是数字，提交字符串的仍是字符串。
func WithCanonical(orig any, canon string) any {
	if s, ok := orig.(string); ok {
		if s == canon {
			return orig
		}
		return canon
	}
	if Str(orig) == canon {
		return orig
	}
	if f, ok := num(canon); ok && fmtNum(f) == canon {
		return f
	}
	return canon
}

// FillDefaults 新购时把「该交却没交」的规格补上默认值（就地改 m），返回补不了的规格编码。
//
// 该交的是：要收费的（paid）、必填的，以及决定它们显不显示的那些规格
// （后者没交，就定不下来该收哪几项）。显示条件不满足的不算没交。
//
// 默认值的取法与选购页一致：配了默认值的用默认值；没配的，选项型取第一项、数值型取下限。
// 必填又没配默认值的不替客户做主，算补不了。
func FillDefaults(specs []Spec, m map[string]any, paid map[string]bool) (missing []string) {
	return fill(specs, m, paid, nil, nil)
}

// FillRevealed 变配时补「因为这次改动才出现」的规格，补法与 FillDefaults 相同。before 是改之前显示着哪些规格：
// 本来就显示、机器上一直没有值的（老机器买的时候还没有这一项）不替客户补。
func FillRevealed(specs []Spec, m map[string]any, paid, before, onMachine map[string]bool) (missing []string) {
	return fill(specs, m, paid, before, onMachine)
}

func fill(specs []Spec, m map[string]any, paid, skip, onMachine map[string]bool) (missing []string) {
	need := map[string]bool{}
	for _, sp := range specs {
		if paid[sp.Code] || sp.Required {
			need[sp.Code] = true
		}
	}
	for grown := true; grown; {
		grown = false
		for _, sp := range specs {
			if !need[sp.Code] {
				continue
			}
			for k := range sp.When {
				if !need[k] && findSpec(specs, k) != nil {
					need[k], grown = true, true
				}
			}
		}
	}
	for filled := true; filled; {
		filled, missing = false, nil
		shown := visible(specs, SelectionOf(m), onMachine)
		for _, sp := range specs {
			if !need[sp.Code] || skip[sp.Code] || !shown[sp.Code] || Str(m[sp.Code]) != "" {
				continue
			}
			v, ok := defaultValue(sp)
			if !ok {
				missing = append(missing, sp.Code)
				continue
			}
			m[sp.Code], filled = v, true
		}
	}
	return missing
}

// defaultValue 规格没提交时该用的值；数值型给数字、其余给字符串，与选购页提交的类型一致。
func defaultValue(sp Spec) (any, bool) {
	numeric := !sp.Free && len(sp.Options) == 0
	use := func(v string) (any, bool) {
		c, ok := Canonical(sp, v)
		if !ok || c == "" || valueReason(sp, c) != "" {
			return nil, false
		}
		if f, isNum := num(c); numeric && isNum {
			return f, true
		}
		return c, true
	}
	if d := strings.TrimSpace(sp.Default); d != "" {
		if v, ok := use(d); ok {
			return v, true
		}
	}
	if sp.Required || sp.Free {
		return nil, false
	}
	if len(sp.Options) > 0 {
		return use(sp.Options[0].Value)
	}
	lo, _, _ := numBounds(sp)
	return use(fmtNum(lo))
}
