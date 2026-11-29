package coupon_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *CouponService) AdminDeleteCouponTemplate(ctx context.Context, c *app.RequestContext, req *coupon.AdminDeleteCouponTemplateReq) (*coupon.CommonResp, int) {
	var resp coupon.CommonResp
	if req.Id <= 0 {
		return &resp, code.CouponTemplateNotFound
	}

	existing := s.couponRepo.AdminFindCouponTemplate(ctx, req.Id)
	if existing == nil {
		return &resp, code.CouponTemplateNotFound
	}

	ok := s.couponRepo.AdminDeleteCouponTemplate(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "AdminDeleteCouponTemplate: delete failed, id=%v", req.Id)
		return &resp, code.CouponTemplateDeleteFailed
	}
	return &resp, code.CouponSuccess
}
