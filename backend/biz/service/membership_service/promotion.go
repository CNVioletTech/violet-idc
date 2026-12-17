package membership_service

import (
	"context"

	"Printf/backend_template/biz/service/promotion_policy"
)

// ActivePromotion 命中某商品的当前生效活动折扣（实现在 promotion_policy，社区版也用它）。
func ActivePromotion(ctx context.Context, productID int64) Discount {
	return promotion_policy.ActivePromotion(ctx, productID)
}

// BestDiscount 综合身份折扣（会员/代理）与活动折扣，取更优（折扣率更低）者返回。
// 阶段 B 约定：活动价与会员/代理折扣不叠乘，取更优，防止价格击穿。
func BestDiscount(ctx context.Context, tenantID, productID int64) Discount {
	identity := ResolveDiscount(ctx, tenantID, productID)
	promo := ActivePromotion(ctx, productID)
	if promo.Rate.LessThan(identity.Rate) {
		return promo
	}
	return identity
}
