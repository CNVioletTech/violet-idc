package coupon_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *CouponService) AdminUpdateCouponTemplate(ctx context.Context, c *app.RequestContext, req *coupon.AdminUpdateCouponTemplateReq) (*coupon.CommonResp, int) {
	var resp coupon.CommonResp
	if req.Id <= 0 {
		return &resp, code.CouponTemplateNotFound
	}

	existing := s.couponRepo.AdminFindCouponTemplate(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "AdminUpdateCouponTemplate: template not found, id=%v", req.Id)
		return &resp, code.CouponTemplateNotFound
	}

	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.CouponType != nil {
		existing.Type = couponTypeToString(*req.CouponType)
	}
	if req.DiscountValue != nil {
		existing.Value = *req.DiscountValue
	}
	if req.MinOrderAmount != nil {
		existing.MinOrderAmount = *req.MinOrderAmount
	}
	if req.PerUserLimit != nil {
		existing.MaxUsesPerUser = int(*req.PerUserLimit)
	}
	if req.TotalCount != nil {
		if *req.TotalCount > 0 {
			existing.MaxUsesTotal = int(*req.TotalCount)
		} else {
			existing.MaxUsesTotal = 0
		}
	}
	// 同 Create：valid_start/valid_end 对应 DB 的 valid_from/valid_to，必须显式解析赋值，
	// 否则改了有效期也存不进去，发券时仍按默认 10 年算
	if req.ValidStart != nil {
		validFrom, ok := parseCouponValidTime(*req.ValidStart)
		if !ok {
			hlog.CtxWarnf(ctx, "AdminUpdateCouponTemplate: invalid valid_start=%q", *req.ValidStart)
			return &resp, code.CouponTemplateInvalidConfig
		}
		// 显式传空串 = 清空该固定日期（落库 NULL）
		existing.ValidFrom = validFrom
	}
	if req.ValidEnd != nil {
		validTo, ok := parseCouponValidTime(*req.ValidEnd)
		if !ok {
			hlog.CtxWarnf(ctx, "AdminUpdateCouponTemplate: invalid valid_end=%q", *req.ValidEnd)
			return &resp, code.CouponTemplateInvalidConfig
		}
		existing.ValidTo = validTo
	}
	if req.ValidityDays != nil {
		existing.ValidDays = zeronull.Int4(*req.ValidityDays)
	}
	if req.Status != nil {
		existing.Status = int16(*req.Status)
	}
	if req.ApplicableProducts != nil {
		existing.ApplicableProducts = req.ApplicableProducts
	}
	if req.ApplicableCategories != nil {
		existing.ApplicableCategories = req.ApplicableCategories
	}

	// validity_type 只有显式传了才切换模式；没传就保持库里原来的那组有效期列不动
	if req.ValidityType != nil {
		if errCode := applyCouponValidity(ctx, existing, *req.ValidityType); errCode != code.CouponSuccess {
			return &resp, errCode
		}
	}

	// code/currency/description/max_discount_amount 表里没有列，落 extra JSONB
	maxDiscount, capOK := normalizeCouponCap(req.MaxDiscountAmount)
	if !capOK {
		hlog.CtxWarnf(ctx, "AdminUpdateCouponTemplate: invalid max_discount_amount=%q", req.GetMaxDiscountAmount())
		return &resp, code.CouponTemplateInvalidConfig
	}
	if ex := req.GetExtra(); ex != nil {
		existing.Extra = ex.AsMap()
	}
	existing.PatchExtra(entity.CouponTemplateExtraPatch{
		Code:              req.Code,
		Currency:          req.Currency,
		Description:       req.Description,
		MaxDiscountAmount: maxDiscount,
	})

	ok := s.couponRepo.AdminUpdateCouponTemplate(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "AdminUpdateCouponTemplate: update failed, id=%v", req.Id)
		return &resp, code.CouponTemplateUpdateFailed
	}
	return &resp, code.CouponSuccess
}
