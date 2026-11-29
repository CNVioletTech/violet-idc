package pricing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
)

// DowngradePreview 降配预览（不退差，下周期生效）架构 §5.3
func (s *PricingService) DowngradePreview(ctx context.Context, c *app.RequestContext, req *pricing.DowngradePreviewReq) (*pricing.DowngradePreviewResp, int) {
	resp := &pricing.DowngradePreviewResp{Currency: currency.Base()}

	// 租户隔离：预览接口只吃一个 service_instance_id，不按租户过滤就能枚举别人的实例，
	// 把对方的实例价格、计费周期、到期时间读出来。找不到租户等同于实例不存在。
	tid, ok := middleware.MustTenantID(c)
	if !ok {
		return resp, code.ServiceInstanceNotFound
	}

	var productID int64
	var oldPriceStr string
	var cycleEnd time.Time
	var billingCycle string
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT product_id, current_price::numeric::text, COALESCE(current_cycle_end, expires_at, NOW()),
		        COALESCE(billing_cycle, '')
		 FROM service_instances WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`,
		req.ServiceInstanceId, tid)
	if err := row.Scan(&productID, &oldPriceStr, &cycleEnd, &billingCycle); err != nil {
		return resp, code.ServiceInstanceNotFound
	}

	// 新规格价格（下周期）
	q := int32(1)
	// 周期必须取实例自己的：不传等于按"不打折"算，年付实例预览出来的下周期价
	// 是月付原价的 12 倍口径，与降配落库时的实算价对不上（DowngradeServiceInstance
	// 传的是同一个值）。别名走 CycleCodeLoose，存量的 half_yearly / 6m 也认。
	instCycle := CycleCodeLoose(billingCycle)
	// billing_type 留 0：同 upgrade_preview，写死 prepaid 会让 postpaid 实例定位不到方案。
	calcResp, c2 := s.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    productID,
		Specs:        req.NewSpecs,
		Quantity:     &q,
		BillingCycle: &instCycle,
	})
	if c2 != code.PricingSuccess {
		return resp, c2
	}
	resp.CurrentCyclePrice = money.Normalize(oldPriceStr)
	resp.NextCyclePrice = money.Normalize(calcResp.FinalPrice)
	resp.EffectiveAt = cycleEnd.Unix()
	return resp, code.PricingSuccess
}
