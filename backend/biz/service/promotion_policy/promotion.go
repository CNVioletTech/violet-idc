// Package promotion_policy 营销活动折扣（promotion_campaigns）：时间窗内、启用、商品匹配的活动价。
//
// 原先写在 membership_service 里，和会员 / 代理折扣一起「取更优」。会员与分销是商业版功能，
// 社区版构建里没有那个包，而营销活动社区版也有，所以活动折扣本身挪到这里；
// membership_service.ActivePromotion / Discount 仍然在，只是转调本包，商业版的取价口径没有变。
package promotion_policy

import (
	"context"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/shopspring/decimal"
)

// Discount 一个折扣：折扣率 (0,1]（1 表示无折扣）与展示名。
type Discount struct {
	Rate decimal.Decimal // 折扣率 (0,1]；1 表示无折扣
	Name string          // 展示名，如 "黄金会员 95折"
}

// ActivePromotion 命中某商品的当前生效活动折扣（时间窗内、启用、商品匹配）。
// 返回 Rate=1 表示无活动。多个命中时取折扣最低（最优）的一个。
func ActivePromotion(ctx context.Context, productID int64) Discount {
	none := Discount{Rate: decimal.NewFromInt(1)}
	if productID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return none
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT name, discount::text, COALESCE(product_ids::text, '')
		FROM promotion_campaigns
		WHERE status = 1 AND now() BETWEEN starts_at AND ends_at`)
	if err != nil {
		return none
	}
	defer rows.Close()

	best := none
	for rows.Next() {
		var name, rateStr, productIDsRaw string
		if rows.Scan(&name, &rateStr, &productIDsRaw) != nil {
			continue
		}
		// 商品范围：空/空数组=全场，否则须包含 productID
		if productIDsRaw != "" && productIDsRaw != "null" && productIDsRaw != "[]" {
			var ids []int64
			if sonic.Unmarshal([]byte(productIDsRaw), &ids) == nil && len(ids) > 0 {
				hit := false
				for _, id := range ids {
					if id == productID {
						hit = true
						break
					}
				}
				if !hit {
					continue
				}
			}
		}
		rate, perr := decimal.NewFromString(rateStr)
		if perr != nil || rate.LessThanOrEqual(decimal.Zero) || rate.GreaterThanOrEqual(decimal.NewFromInt(1)) {
			continue
		}
		if rate.LessThan(best.Rate) {
			best = Discount{Rate: rate, Name: name}
		}
	}
	return best
}
