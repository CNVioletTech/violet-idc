package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// BatchSavePricingTier 替换某计价项下的全部阶梯
func (s *PricingService) BatchSavePricingTier(ctx context.Context, c *app.RequestContext, req *pricing.BatchSavePricingTierReq) (*pricing.CommonResp, int) {
	resp := &pricing.CommonResp{}

	itemID := req.GetItemId()
	if itemID <= 0 {
		return resp, code.PricingItemNotFound
	}
	if existing := s.pricingRepo.FindPricingItemByID(ctx, itemID); existing == nil {
		return resp, code.PricingItemNotFound
	}

	tiers := make([]*entity.PricingTier, 0, len(req.GetTiers()))
	for _, in := range req.GetTiers() {
		if in == nil {
			continue
		}
		t := &entity.PricingTier{
			PricingItemId: itemID,
			TierStart:     in.GetStartQuantity(),
			UnitPrice:     in.GetUnitPrice(),
			FlatFee:       in.GetFlatPrice(),
		}
		if t.FlatFee == "" {
			t.FlatFee = "0"
		}
		if end := in.GetEndQuantity(); end != "" {
			s := end
			t.TierEnd = &s
		}
		tiers = append(tiers, t)
	}

	if !s.pricingRepo.BatchSavePricingTier(ctx, itemID, tiers) {
		hlog.CtxErrorf(ctx, "batch save pricing_tiers failed, item_id=%v", itemID)
		return resp, code.PricingTierBatchSaveFailed
	}
	return resp, code.PricingSuccess
}
