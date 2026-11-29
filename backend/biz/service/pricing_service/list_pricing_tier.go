package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListPricingTier 列出某计价项下的全部阶梯
func (s *PricingService) ListPricingTier(ctx context.Context, c *app.RequestContext, req *pricing.ListPricingTierReq) (*pricing.ListPricingTierResp, int) {
	resp := &pricing.ListPricingTierResp{List: []*pricing.PricingTierInfo{}, Count: 0}

	result := s.pricingRepo.ListPricingTier(ctx, &repo.ListPricingTierReq{ItemId: req.GetItemId()})
	if result == nil {
		return resp, code.PricingSuccess
	}
	for i := range result.List {
		resp.List = append(resp.List, tierEntityToInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return resp, code.PricingSuccess
}

// tierEntityToInfo 实体 → proto Info
func tierEntityToInfo(t *entity.PricingTier) *pricing.PricingTierInfo {
	if t == nil {
		return nil
	}
	endQty := ""
	if t.TierEnd != nil {
		endQty = *t.TierEnd
	}
	return &pricing.PricingTierInfo{
		Id:            t.Id,
		PricingItemId: t.PricingItemId,
		StartQuantity: t.TierStart,
		EndQuantity:   endQty,
		UnitPrice:     t.UnitPrice,
		FlatPrice:     t.FlatFee,
		CreatedAt:     formatJsonTime(t.CreatedAt),
		UpdatedAt:     formatJsonTime(t.UpdatedAt),
	}
}
