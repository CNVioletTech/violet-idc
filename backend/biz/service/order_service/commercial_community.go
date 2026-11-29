package order_service

// 社区版：没有风控、渠道码、会员、推广返佣与代理商授信（商业版见 commercial_pro.go）。

import (
	"context"

	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

func riskCheckOrder(context.Context, int64, string) int { return code.Success }

// resolveCheckoutCode 码原样当优惠券码用。
func resolveCheckoutCode(_ context.Context, _ int64, raw string) (string, int) { return raw, code.Success }

func accrueAfterPaid(context.Context, int64, int64, string) {}

// creditLimitOf 没有代理商月结授信：余额扣完即止。
func creditLimitOf(context.Context, pgx.Tx, int64) decimal.Decimal { return decimal.Zero }

// checkOpenAPIQuota 没有开放供货 API（商业版见 open_api_guard.go）。
func checkOpenAPIQuota(context.Context, *app.RequestContext, int64, string) (int, func()) {
	return code.OrderSuccess, func() {}
}
