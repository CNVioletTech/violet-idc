package order_service

// 下单 / 付款链路上的商业版联动：风控、渠道码、会员消费累计、推广返佣、代理商月结授信。
// 社区版构建里换成 commercial_community.go 的空实现。调用点各只有一行，见 pay_order.go /
// complete_gateway_payment.go / create_order.go。

import (
	"context"

	"Printf/backend_template/biz/service/channel_service"
	"Printf/backend_template/biz/service/membership_service"
	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/biz/service/risk_service"
	"Printf/backend_template/pkg/money"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// riskCheckOrder 风控前置：来源 IP / 租户联系方式命中黑名单则拒单。
var riskCheckOrder = risk_service.CheckOrder

// resolveCheckoutCode 优惠券码框里填的可能是渠道码：绑定渠道 + 发券，换成发的那张券。
var resolveCheckoutCode = channel_service.ResolveCheckoutCode

// accrueAfterPaid 订单付清后：会员消费累计 + 自动升级，再给推广人记佣（待结算）。顺序与拆分前一致。
func accrueAfterPaid(ctx context.Context, tenantID, orderID int64, payable string) {
	membership_service.AccrueSpent(ctx, tenantID, payable)
	referral_service.AccrueCommission(ctx, tenantID, orderID, payable)
}

// creditLimitOf 取该租户可用的授信额度。
//
// 只有「已通过审核 且 结算模式为 credit」的代理商才有额度；
// 其余租户一律 0，也就是余额扣完即止——普通客户绝不能透支。
func creditLimitOf(ctx context.Context, tx pgx.Tx, tenantID int64) decimal.Decimal {
	var raw string
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(t.credit_limit, 0)::text
		FROM tenants t
		JOIN resellers r ON r.tenant_id = t.id AND r.status = 2 AND r.settle_mode = 'credit'
		WHERE t.id = $1 AND t.deleted_at IS NULL`, tenantID).Scan(&raw)
	if err != nil {
		return decimal.Zero
	}
	d := money.Parse(raw)
	if d.IsNegative() {
		return decimal.Zero
	}
	return d
}

