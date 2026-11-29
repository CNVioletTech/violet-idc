package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeletePricingItem 硬删除单条计价项（阶梯随之级联删除）
func (s *PricingService) DeletePricingItem(ctx context.Context, c *app.RequestContext, req *pricing.DeletePricingItemReq) (*pricing.CommonResp, int) {
	resp := &pricing.CommonResp{}

	if !s.pricingRepo.DeletePricingItem(ctx, req.GetId()) {
		hlog.CtxErrorf(ctx, "delete pricing_item failed, id=%v", req.GetId())
		return resp, code.PricingPlanDeleteFailed
	}
	return resp, code.PricingSuccess
}
