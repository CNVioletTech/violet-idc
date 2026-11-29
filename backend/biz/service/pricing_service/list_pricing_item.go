package pricing_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListPricingItem 列出某计价方案下的全部计价项
func (s *PricingService) ListPricingItem(ctx context.Context, c *app.RequestContext, req *pricing.ListPricingItemReq) (*pricing.ListPricingItemResp, int) {
	resp := &pricing.ListPricingItemResp{List: []*pricing.PricingItemInfo{}, Count: 0}

	result := s.pricingRepo.ListPricingItem(ctx, &repo.ListPricingItemReq{PlanId: req.GetPlanId()})
	if result == nil {
		return resp, code.PricingSuccess
	}
	for i := range result.List {
		resp.List = append(resp.List, itemEntityToInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return resp, code.PricingSuccess
}

// itemEntityToInfo 实体 → proto Info
func itemEntityToInfo(it *entity.PricingItem) *pricing.PricingItemInfo {
	if it == nil {
		return nil
	}
	maxQty := ""
	if mq := int32(it.MaxQuantity); mq > 0 {
		maxQty = intToStr(int(mq))
	}
	return &pricing.PricingItemInfo{
		Id:            it.Id,
		PricingPlanId: it.PlanId,
		SpecCode:      it.SpecCode,
		Name:          it.SpecValue, // proto 用 name 承载实体的 spec_value（或描述）
		PriceType:     it.PriceType,
		UnitPrice:     it.UnitPrice,
		Unit:          string(it.Unit),
		MinQuantity:   intToStr(it.MinQuantity),
		MaxQuantity:   maxQty,
		SortOrder:     int32(it.SortOrder),
		CreatedAt:     formatJsonTime(it.CreatedAt),
		UpdatedAt:     formatJsonTime(it.UpdatedAt),
	}
}

func intToStr(n int) string {
	// 简易实现，避免再引 strconv
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	buf := [20]byte{}
	pos := len(buf)
	for n > 0 {
		pos--
		buf[pos] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}
