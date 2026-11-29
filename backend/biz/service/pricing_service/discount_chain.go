package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/pricing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shopspring/decimal"
)

// applyIdentityDiscount 在周期折扣后的金额上应用租户身份折扣（会员等级；
// B1 分销上线后由 membership_service.ResolveDiscount 内部优先返回代理折扣）。
//
// 折扣叠加约定：最终价 = 原价 × 周期折扣 × 身份折扣 − 优惠券（订单层）。
// 未登录/无租户（tenant_id 未注入）时原样返回。折扣金额与名称写入 resp
// 供购买页展示，且计入 discount_amount 总优惠。
func applyIdentityDiscount(ctx context.Context, c *app.RequestContext, productID int64, amount decimal.Decimal, resp *pricing.CalculatePriceResp) decimal.Decimal {
	var tenantID int64
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt {
			tenantID = t
		}
	}
	// 活动折扣对匿名用户也生效；身份折扣需登录。取二者更优。
	d := bestDiscount(ctx, tenantID, productID)
	if d.Rate.GreaterThanOrEqual(decimal.NewFromInt(1)) {
		return amount
	}
	discounted := amount.Mul(d.Rate).Round(2)
	resp.MemberDiscount = formatAmt(amount.Sub(discounted))
	resp.MemberDiscountName = d.Name
	return discounted
}
