package pricing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shopspring/decimal"
)

// RenewalPreview 续费价格预览（含周期折扣）架构 §6.4
func (s *PricingService) RenewalPreview(ctx context.Context, c *app.RequestContext, req *pricing.RenewalPreviewReq) (*pricing.RenewalPreviewResp, int) {
	resp := &pricing.RenewalPreviewResp{Currency: currency.Base(), Cycles: req.Cycles}

	// 租户隔离：预览接口只吃一个 service_instance_id，不按租户过滤就能枚举别人的实例，
	// 把对方的实例价格、计费周期、到期时间读出来。找不到租户等同于实例不存在。
	tid, ok := middleware.MustTenantID(c)
	if !ok {
		return resp, code.ServiceInstanceNotFound
	}

	var perCycleStr string
	var billingCycle string
	var billingType string
	var productID int64
	var cycleEnd time.Time
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT product_id, current_price::numeric::text, COALESCE(billing_cycle, 'monthly'),
		        COALESCE(billing_type, ''), COALESCE(current_cycle_end, expires_at, NOW())
		 FROM service_instances WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`,
		req.ServiceInstanceId, tid)
	if err := row.Scan(&productID, &perCycleStr, &billingCycle, &billingType, &cycleEnd); err != nil {
		return resp, code.ServiceInstanceNotFound
	}
	// 实例所在线路关了「续费」（第三步一期）：试算一并拦下，免得客户看到价格却下不了单
	if r := route_policy.RenewBlocked(ctx, req.ServiceInstanceId); r != nil {
		errdetail.Set(ctx, "线路「"+r.Name+"」")
		return resp, code.RouteRenewDisabled
	}

	// 方案配了 renewal_price 就按续费价试算，否则沿用现价。
	// 与 RenewServiceInstance 下单、billing_cycle_check 自动续费扣费同一入口，
	// 保证"试算看到的价"就是"实际扣的钱"。
	perCycleStr = renewal_policy.ResolvePerCycle(ctx, renewal_policy.Input{
		ProductID:    productID,
		BillingType:  billingType,
		BillingCycle: billingCycle,
		CurrentPrice: perCycleStr,
	}).PerCycle

	perCycle := money.Parse(perCycleStr)
	subtotal := perCycle.Mul(decimal.NewFromInt(int64(req.Cycles)))
	// 多周期折扣（与 calculate_price 一致）
	total := subtotal.Mul(periodsDiscount(req.Cycles))
	discount := subtotal.Sub(total)

	resp.PerCyclePrice = money.Format(perCycle)
	resp.Subtotal = money.Format(subtotal)
	resp.DiscountAmount = money.Format(discount)
	resp.Total = money.Format(total)

	// 续费后的预测到期时间
	monthsToAdd := int(req.Cycles)
	switch billingCycle {
	case "yearly", "annually", "year":
		monthsToAdd *= 12
	case "quarterly":
		monthsToAdd *= 3
	case "semi_annually":
		monthsToAdd *= 6
	case "biennially":
		monthsToAdd *= 24
	case "triennially":
		monthsToAdd *= 36
	}
	resp.NewExpiresAt = cycleEnd.AddDate(0, monthsToAdd, 0).Unix()
	return resp, code.PricingSuccess
}

// periodsDiscount 按续费周期数的折扣表（与 cycleDiscount 的档位一致，键为周期数）
func periodsDiscount(cycles int32) decimal.Decimal {
	switch cycles {
	case 3:
		return decimal.RequireFromString("0.95")
	case 6:
		return decimal.RequireFromString("0.90")
	case 12:
		return decimal.RequireFromString("0.85")
	case 24:
		return decimal.RequireFromString("0.80")
	case 36:
		return decimal.RequireFromString("0.75")
	}
	return decimal.RequireFromString("1.00")
}
