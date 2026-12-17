package billing_engine

import (
	"context"

	"Printf/backend_template/biz/service/membership_service"
	"Printf/backend_template/internal/config"
)

// runMembershipRecalibrate 每日校准租户会员等级（等级配置调整后的兜底）。
func runMembershipRecalibrate(ctx context.Context, _ *config.BillingConfig) {
	membership_service.RecalibrateAll(ctx)
}
