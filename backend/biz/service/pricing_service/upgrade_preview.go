package pricing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
)

// UpgradePreview 升配价差预览 (架构 §5.3)。新价、差价和升配下单用同一套（change_quote.go）：预览价就是实收价。
func (s *PricingService) UpgradePreview(ctx context.Context, c *app.RequestContext, req *pricing.UpgradePreviewReq) (*pricing.UpgradePreviewResp, int) {
	resp := &pricing.UpgradePreviewResp{Currency: currency.Base()}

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

	// 线路（第三步一期）：与升级下单同一个判定（route_policy.ChangeGate）——实例所在线路关了「升级」拦下；
	// 由线路决定的规格不许改；没归线路的老实例改这些规格 = 换线路，按新购口径判定目标线路。降级不走这个接口。
	gate := route_policy.ChangeInput{InstanceID: si.Id, ProductID: si.ProductId, TenantID: tid, Upgrade: true}
	gate.Current, _ = any(si.Specs).(map[string]any)
	if req.NewSpecs != nil {
		gate.Want = req.NewSpecs.AsMap()
	}
	if f := route_policy.ChangeGate(ctx, gate); f != nil {
		if f.Detail != "" {
			errdetail.Set(ctx, f.Detail)
		}
		return resp, f.Code
	}

	quote, rc := s.QuoteChange(ctx, c, si, req.NewSpecs)
	if rc != code.PricingSuccess {
		return resp, rc
	}
	diff, remaining, rc := UpgradeDiff(ctx, globals.DB.Pool, si, quote.Price, quote.SetupFee, time.Now())
	if rc != code.Success {
		return resp, rc
	}
	resp.OldPeriodTotal = money.Normalize(si.CurrentPrice)
	resp.NewPeriodTotal = money.Format(quote.Price)
	resp.RemainingValue = money.Format(remaining)
	resp.Difference = money.Format(diff)
	return resp, code.PricingSuccess
}
