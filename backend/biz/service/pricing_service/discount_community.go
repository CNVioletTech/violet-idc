package pricing_service

import (
	"context"

	"Printf/backend_template/biz/service/promotion_policy"
)

// bestDiscount 社区版：没有会员等级与代理折扣，只有营销活动折扣（商业版见 discount_pro.go）。
func bestDiscount(ctx context.Context, _ int64, productID int64) promotion_policy.Discount {
	return promotion_policy.ActivePromotion(ctx, productID)
}
