package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeletePricingPlan 软删除计价方案
func (s *PricingService) DeletePricingPlan(ctx context.Context, c *app.RequestContext, req *pricing.DeletePricingPlanReq) (*pricing.CommonResp, int) {
	resp := &pricing.CommonResp{}

	if !s.pricingRepo.DeletePricingPlan(ctx, req.GetId()) {
		hlog.CtxErrorf(ctx, "delete pricing_plan failed, id=%v", req.GetId())
		return resp, code.PricingPlanDeleteFailed
	}
	return resp, code.PricingSuccess
}
