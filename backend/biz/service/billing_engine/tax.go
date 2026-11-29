package billing_engine

import (
	"context"

	"Printf/backend_template/internal/globals"

	"github.com/shopspring/decimal"
)

// activeTaxRate 取当前生效税率（启用中的第一条）。
// 返回 (税率, 是否价内税, 是否存在)。查询失败按无税处理。
func activeTaxRate(ctx context.Context) (decimal.Decimal, bool, bool) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return decimal.Zero, true, false
	}
	var rateStr string
	var inclusive bool
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT rate::text, is_inclusive FROM tax_rates WHERE status = 1 ORDER BY id LIMIT 1`,
	).Scan(&rateStr, &inclusive)
	if err != nil {
		return decimal.Zero, true, false
	}
	rate, err := decimal.NewFromString(rateStr)
	if err != nil || rate.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero, true, false
	}
	return rate, inclusive, true
}

// applyTax 按当前税率把账单金额拆分为 (总额, 不含税小计, 税额)。
//   - 价内税: 总额不变, 税额 = 总额*r/(1+r), 小计 = 总额 - 税额
//   - 价外税: 小计 = 原金额, 税额 = 小计*r, 总额 = 小计 + 税额
//
// 无生效税率时 税额=0, 小计=总额。
func applyTax(ctx context.Context, amount decimal.Decimal) (total, subtotal, tax decimal.Decimal) {
	rate, inclusive, ok := activeTaxRate(ctx)
	if !ok {
		return amount, amount, decimal.Zero
	}
	if inclusive {
		total = amount
		tax = amount.Mul(rate).Div(decimal.NewFromInt(1).Add(rate)).Round(2)
		subtotal = total.Sub(tax)
		return total, subtotal, tax
	}
	subtotal = amount
	tax = amount.Mul(rate).Round(2)
	total = subtotal.Add(tax)
	return total, subtotal, tax
}
