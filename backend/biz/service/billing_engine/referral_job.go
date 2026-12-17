package billing_engine

import (
	"context"

	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/internal/config"
)

// runReferralSettlement 每日结算到期的推广佣金（延迟期满入推广人余额）。
func runReferralSettlement(ctx context.Context, _ *config.BillingConfig) {
	referral_service.SettleDue(ctx)
}
