package pricing_service

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// BatchSavePricingItem 替换某方案下的全部计价项。
// 原来有、这次交空的，要带 confirm_empty 才清空（见 utils.BlockReplaceToEmpty）。
func (s *PricingService) BatchSavePricingItem(ctx context.Context, c *app.RequestContext, req *pricing.BatchSavePricingItemReq) (*pricing.CommonResp, int) {
	resp := &pricing.CommonResp{}

	planID := req.GetPlanId()
	if planID <= 0 {
		return resp, code.PricingPlanNotFound
	}
	if existing := s.pricingRepo.FindPricingPlanByID(ctx, planID); existing == nil {
		return resp, code.PricingPlanNotFound
	}

	items := make([]*entity.PricingItem, 0, len(req.GetItems()))
	for _, in := range req.GetItems() {
		if in == nil {
			continue
		}
		it := &entity.PricingItem{
			// 带 id 的是已存在的计价项：原地更新，挂在它下面的阶梯才能保住
			Id:        in.GetId(),
			PlanId:    planID,
			SpecCode:  in.GetSpecCode(),
			SpecValue: in.GetName(),
			PriceType: in.GetPriceType(),
			UnitPrice: in.GetUnitPrice(),
			Unit:      zeronull.Text(in.GetUnit()),
			SortOrder: int(in.GetSortOrder()),
			SetupFee:  "0",
		}
		if it.UnitPrice == "" {
			it.UnitPrice = "0"
		}
		// 没传才按 1；显式传 0 要保留——跟随上游的数量型规格（数据盘可选 0 GB、
		// 是否型的「否」）靠 min_quantity=0 才不会把 0 当 1 计费
		it.MinQuantity = 1
		if mq := in.GetMinQuantity(); mq != "" {
			if v, err := strconv.Atoi(mq); err == nil && v >= 0 {
				it.MinQuantity = v
			}
		}
		if mx := in.GetMaxQuantity(); mx != "" {
			if v, err := strconv.Atoi(mx); err == nil && v > 0 {
				it.MaxQuantity = zeronull.Int4(int32(v))
			}
		}
		items = append(items, it)
	}

	// 库里原来有、这次交上来是空的：没带确认标记就拦下（页面没取到数据时交上来的就是空列表）
	if len(items) == 0 {
		var existing int64
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM pricing_items WHERE plan_id = $1`, planID).Scan(&existing); err != nil {
			hlog.CtxErrorf(ctx, "count pricing_items failed, plan_id=%v: %v", planID, err)
			return resp, code.PricingItemBatchSaveFailed
		}
		if utils.BlockReplaceToEmpty(ctx, c, 0, existing, "计价项") {
			return resp, code.ReplaceToEmptyNeedsConfirm
		}
	}

	if !s.pricingRepo.BatchSavePricingItem(ctx, planID, items) {
		hlog.CtxErrorf(ctx, "batch save pricing_items failed, plan_id=%v", planID)
		return resp, code.PricingItemBatchSaveFailed
	}
	return resp, code.PricingSuccess
}
