package coupon_service

import "context"

// redeemChannelCode 社区版没有渠道码（商业版见 channel_pro.go）。
func redeemChannelCode(context.Context, int64, string) (bool, int) { return false, 0 }
