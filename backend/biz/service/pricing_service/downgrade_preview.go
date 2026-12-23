package pricing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
)

// DowngradePreview 降配预览（不退差，下周期生效）架构 §5.3。下周期价就是降完以后续一期实收的价：降配后的单价
// 和降配落库时算的是同一套（QuoteDowngrade），方案有续费价的按续费价，和续费同一个判定（renewal_policy）。
func (s *PricingService) DowngradePreview(ctx context.Context, c *app.RequestContext, req *pricing.DowngradePreviewReq) (*pricing.DowngradePreviewResp, int) {
	resp := &pricing.DowngradePreviewResp{Currency: currency.Base()}

	// 租户隔离：预览接口只吃一个 service_instance_id，不按租户过滤就能枚举别人的实例，
	// 把对方的实例价格、计费周期、到期时间读出来。找不到租户等同于实例不存在。
	tid, ok := middleware.MustTenantID(c)
	if !ok {
		return resp, code.ServiceInstanceNotFound
	}
	si := repo.NewServiceInstanceRepo().FindByID(ctx, req.ServiceInstanceId)
	if si == nil || si.TenantId != tid {
		return resp, code.ServiceInstanceNotFound
	}
	quote, rc := s.QuoteDowngrade(ctx, c, si, req.NewSpecs)
	if rc != code.PricingSuccess {
		return resp, rc
	}
	// 降配在付过钱的时间用完以后生效 = 到期日。手动续费不推进 current_cycle_end，那一列只在没有到期日时用
	effective := time.Now()
	for _, t := range []time.Time{time.Time(si.ExpiresAt), time.Time(si.CurrentCycleEnd)} {
		if !t.IsZero() {
			effective = t
			break
		}
	}
	resp.CurrentCyclePrice = money.Normalize(si.CurrentPrice)
	resp.NextCyclePrice = renewal_policy.ResolvePerCycle(ctx, renewal_policy.Input{
		ProductID:    si.ProductId,
		BillingType:  si.BillingType,
		BillingCycle: string(si.BillingCycle),
		CurrentPrice: si.CurrentPrice,
		PendingPrice: money.Format(quote.Price),
	}).PerCycle
	resp.EffectiveAt = effective.Unix()
	return resp, code.PricingSuccess
}
