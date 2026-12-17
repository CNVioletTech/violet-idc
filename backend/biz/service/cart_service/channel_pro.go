package cart_service

import "Printf/backend_template/biz/service/channel_service"

// resolveCheckoutCode 优惠券码框里填的可能是渠道码（商业版）：绑定渠道 + 发券，换成发的那张券。
var resolveCheckoutCode = channel_service.ResolveCheckoutCode
