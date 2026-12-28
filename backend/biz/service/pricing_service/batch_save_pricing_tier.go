package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// BatchSavePricingTier 替换某计价项下的全部阶梯。
// 原来有、这次交空的，要带 confirm_empty 才清空（见 utils.BlockReplaceToEmpty）。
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

	// 库里原来有、这次交上来是空的：没带确认标记就拦下
	if len(tiers) == 0 {
		var existing int64
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM pricing_tiers WHERE pricing_item_id = $1`, itemID).Scan(&existing); err != nil {
			hlog.CtxErrorf(ctx, "count pricing_tiers failed, item_id=%v: %v", itemID, err)
			return resp, code.PricingTierBatchSaveFailed
		}
		if utils.BlockReplaceToEmpty(ctx, c, 0, existing, "阶梯") {
			return resp, code.ReplaceToEmptyNeedsConfirm
		}
	}

	if !s.pricingRepo.BatchSavePricingTier(ctx, itemID, tiers) {
		hlog.CtxErrorf(ctx, "batch save pricing_tiers failed, item_id=%v", itemID)
		return resp, code.PricingTierBatchSaveFailed
	}
	return resp, code.PricingSuccess
}
