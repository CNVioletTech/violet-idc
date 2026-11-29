package billing_engine

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

// priceMetric 按商品有效计价方案对单个计量指标计价 (architecture §4.4)。
//
// 匹配 pricing_items.spec_code == metricCode：
//   - price_type=tiered   → 命中 [tier_start, tier_end) 阶梯: unit_price*qty + flat_fee
//   - 其他 (per_unit/fixed) → unit_price * qty
//
// 找不到计价项时返回 0（未定价的指标不产生费用）。
func priceMetric(ctx context.Context, productID int64, metricCode string, qty decimal.Decimal) (amount decimal.Decimal, unitPrice string) {
	var (
		itemID    int64
		priceType string
		freeQuota string
	)
	row := globals.DB.Pool.QueryRow(ctx, `
		SELECT pi.id, pi.price_type, pi.unit_price::numeric::text, COALESCE(pi.free_quota::numeric, 0)::text
		FROM pricing_items pi
		JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pp.product_id = $1 AND pp.status = 1 AND pp.deleted_at IS NULL
		  AND pi.spec_code = $2
		ORDER BY pp.priority DESC, pi.id ASC
		LIMIT 1`, productID, metricCode)
	if err := row.Scan(&itemID, &priceType, &unitPrice, &freeQuota); err != nil {
		return decimal.Zero, "0.00"
	}
	unit := money.Parse(unitPrice)

	// 扣除免费额度
	if free := money.Parse(freeQuota); free.IsPositive() {
		qty = qty.Sub(free)
		if qty.IsNegative() {
			qty = decimal.Zero
		}
	}

	if priceType == "tiered" {
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT tier_start::numeric::text, tier_end::numeric::text, unit_price::numeric::text, flat_fee::numeric::text
			FROM pricing_tiers WHERE pricing_item_id = $1 ORDER BY tier_start::numeric ASC`, itemID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var startStr, unitStr, flatStr string
				var endStr *string
				if err := rows.Scan(&startStr, &endStr, &unitStr, &flatStr); err != nil {
					continue
				}
				start := money.Parse(startStr)
				if qty.LessThan(start) {
					continue
				}
				if endStr != nil {
					end := money.Parse(*endStr)
					if qty.GreaterThanOrEqual(end) {
						continue
					}
				}
				tierUnit := money.Parse(unitStr)
				return tierUnit.Mul(qty).Add(money.Parse(flatStr)), money.Format(tierUnit)
			}
		}
	}
	return unit.Mul(qty), money.Format(unit)
}
