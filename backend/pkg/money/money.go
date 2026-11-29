// Package money 统一金额运算。
//
// 系统内金额以十进制字符串流转（DB numeric ↔ Go string），本包基于
// shopspring/decimal 提供精确运算；业务代码不得再用 float64 做金额计算。
// 简单的一步运算用字符串便捷函数（Add/Sub/MulInt），多步计算用
// Parse 取 decimal.Decimal 累算后 Format 落回字符串。
package money

import (
	"errors"
	"strings"

	"github.com/shopspring/decimal"
)

// 解析上限：金额字符串在进入 decimal 之前必须先过量级/精度闸。
//
// shopspring/decimal 内部是 big.Int 系数 + int32 指数，NewFromString 对
// "1e999999999" 这种科学计数法输入毫秒级返回（只是记下 exp=999999999），
// 代价全部推迟到第一次 Round/Cmp/StringFixed —— 那时要把系数对齐到 10^9 位，
// 单次 Format 耗时数秒、产出 10MB 字符串。而 POST /api/v1/pricing/calculate
// 是 JWTAuthOptional（匿名可达），specs 里的数量原样进 money.Parse，
// 于是一条几十字节的请求就能打满一颗 CPU。
//
// 闸门必须在任何 Cmp/Round 之前，靠系数位数 + 指数推算量级，绝不能先做比较。
const (
	// MaxScale 允许的最大小数位。取 8 而不是更小：exchange_rates.rate 与
	// orders.exchange_rate 是 numeric(20,8)，汇率必须能原样解析回来。
	MaxScale = 8
	// MaxIntDigits 允许的最大整数位数，即 |x| < 1e16。
	// 取 16 覆盖库里最宽的 numeric（precision-scale 最大 16），
	// 同时也容得下按字节计量的用量（1PB ≈ 1e15）。
	MaxIntDigits = 16
	// maxLiteralLen 字面量长度上限：先挡超长输入，再谈解析。
	maxLiteralLen = 64
)

// ErrOutOfRange 金额超出允许的量级或小数位。
var ErrOutOfRange = errors.New("money: amount out of range")

// inRange 判断已解析的 decimal 是否落在允许区间。
//
// 量级用「系数位数 + 指数」推算：value = coeff × 10^exp，coeff 有 n 位则
// |value| < 10^(n+exp)。绝不能改用 d.Cmp(上限)——Cmp 会把两个数对齐到同一
// 指数，对 1e999999999 等于当场造一个十亿位的 big.Int，正是要防的那件事。
func inRange(d decimal.Decimal) bool {
	exp := int(d.Exponent())
	if exp < -MaxScale || exp > MaxIntDigits {
		return false
	}
	return d.NumDigits()+exp <= MaxIntDigits
}

// Parse 宽松解析：空串、非法输入、超限输入一律返回 0
// （与历史 parseMoney 行为一致，适用于容忍脏数据的读路径）。
// 写路径校验请用 ParseStrict。
func Parse(s string) decimal.Decimal {
	d, err := ParseStrict(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

// ParseStrict 严格解析，非法或超限输入返回 error。
func ParseStrict(s string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if len(s) > maxLiteralLen {
		return decimal.Zero, ErrOutOfRange
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, err
	}
	// 零值单独放行并归一化：0 本身没有量级问题，但 "0e999999999" 保留着
	// 巨大的指数，后续 rescale 一样会炸。
	if d.IsZero() {
		return decimal.Zero, nil
	}
	if !inRange(d) {
		return decimal.Zero, ErrOutOfRange
	}
	return d, nil
}

// Format 格式化为 2 位小数字符串（四舍五入），订单/账单金额精度。
func Format(d decimal.Decimal) string {
	return d.StringFixed(2)
}

// Format4 格式化为 4 位小数字符串，资产账户余额/流水精度。
func Format4(d decimal.Decimal) string {
	return d.StringFixed(4)
}

// Normalize 把任意金额字符串规整为 2 位小数字符串。
func Normalize(s string) string {
	return Format(Parse(s))
}

// Add 返回 a+b。
func Add(a, b string) string {
	return Format(Parse(a).Add(Parse(b)))
}

// Sub 返回 a-b（可为负）。
func Sub(a, b string) string {
	return Format(Parse(a).Sub(Parse(b)))
}

// SubFloor0 返回 a-b，负值截断为 0。
func SubFloor0(a, b string) string {
	r := Parse(a).Sub(Parse(b))
	if r.IsNegative() {
		r = decimal.Zero
	}
	return Format(r)
}

// MulInt 返回 a*n。
func MulInt(a string, n int64) string {
	return Format(Parse(a).Mul(decimal.NewFromInt(n)))
}

// Cmp 比较 a、b：a<b 返回 -1，相等返回 0，a>b 返回 1。
func Cmp(a, b string) int {
	return Parse(a).Cmp(Parse(b))
}

// IsPositive 判断 s > 0。
func IsPositive(s string) bool {
	return Parse(s).IsPositive()
}
