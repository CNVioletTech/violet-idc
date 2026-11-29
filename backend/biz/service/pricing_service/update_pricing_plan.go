package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// UpdatePricingPlan 更新计价方案（部分字段）
func (s *PricingService) UpdatePricingPlan(ctx context.Context, c *app.RequestContext, req *pricing.UpdatePricingPlanReq) (*pricing.CommonResp, int) {
	resp := &pricing.CommonResp{}

	existing := s.pricingRepo.FindPricingPlanByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "pricing_plan not found, id=%v", req.GetId())
		return resp, code.PricingPlanNotFound
	}

	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.BillingType != nil {
		if s := billingTypeIntToStr(*req.BillingType); s != "" {
			existing.BillingType = s
		}
	}
	if req.BillingCycle != nil {
		existing.BillingCycle = zeronull.Text(billingCycleIntToStr(*req.BillingCycle))
	}
	if req.BasePrice != nil {
		existing.BasePrice = *req.BasePrice
	}
	if req.Currency != nil {
		existing.Currency = *req.Currency
	}
	if req.Status != nil {
		existing.Status = int16(*req.Status)
	}
	if req.Priority != nil {
		existing.Priority = int(*req.Priority)
	}
	// 续费价：不传 = 不改动；传空串 = 清空（续费回到沿用现价）；
	// 传了非法值直接报错，不静默清空。
	if req.RenewalPrice != nil {
		rp, ok := parseRenewalPrice(req.RenewalPrice)
		if !ok {
			hlog.CtxWarnf(ctx, "update pricing_plan: 非法续费价 %q, id=%v", *req.RenewalPrice, req.GetId())
			return resp, code.PricingPlanUpdateFailed
		}
		existing.RenewalPrice = rp
	}

	if !s.pricingRepo.UpdatePricingPlan(ctx, existing) {
		hlog.CtxErrorf(ctx, "update pricing_plan failed, id=%v", req.GetId())
		return resp, code.PricingPlanUpdateFailed
	}
	return resp, code.PricingSuccess
}
