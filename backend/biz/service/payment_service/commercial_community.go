package payment_service

// 社区版：没有会员等级与推广返佣，退款时不用冲减（商业版见 commercial_pro.go）。

import (
	"context"

	"github.com/shopspring/decimal"
)

func deductMemberSpent(context.Context, int64, string) {}

func reverseReferralByOrderRatio(context.Context, int64, string, decimal.Decimal) {}
