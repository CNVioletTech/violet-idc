package coupon_service

import (
	"context"

	"Printf/backend_template/biz/service/channel_service"
	"Printf/backend_template/pkg/code"
)

// redeemChannelCode 兑换框里填的是渠道码（商业版）：绑定渠道 + 发券。handled=false 表示不是渠道码，按优惠券码继续。
func redeemChannelCode(ctx context.Context, tenantID int64, raw string) (handled bool, ret int) {
	if !channel_service.IsChannelCode(ctx, raw) {
		return false, 0
	}
	if _, ret := channel_service.Bind(ctx, tenantID, raw, channel_service.SourceRedeem); ret != code.ChannelSuccess {
		return true, ret
	}
	return true, code.CouponSuccess
}
