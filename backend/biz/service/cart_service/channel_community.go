package cart_service

import (
	"context"

	"Printf/backend_template/pkg/code"
)

// resolveCheckoutCode 社区版没有渠道码：码原样当优惠券码用（商业版见 channel_pro.go）。
func resolveCheckoutCode(_ context.Context, _ int64, raw string) (string, int) { return raw, code.Success }
