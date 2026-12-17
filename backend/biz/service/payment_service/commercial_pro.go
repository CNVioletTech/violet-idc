package payment_service

// 退款时的商业版联动：会员累计消费冲减、推广佣金按比例冲回。社区版见 commercial_community.go。

import (
	"Printf/backend_template/biz/service/membership_service"
	"Printf/backend_template/biz/service/referral_service"
)

var (
	deductMemberSpent           = membership_service.DeductSpent
	reverseReferralByOrderRatio = referral_service.ReverseByOrderRatio
)
