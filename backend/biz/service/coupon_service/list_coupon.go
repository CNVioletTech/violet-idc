package coupon_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ListCoupon 当前用户所属租户的可用优惠券列表（默认仅返回 status=1 且未过期）
func (s *CouponService) ListCoupon(ctx context.Context, c *app.RequestContext, req *coupon.ListCouponReq) (*coupon.ListCouponResp, int) {
	var resp coupon.ListCouponResp

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		hlog.CtxWarnf(ctx, "ListCoupon: missing user identity")
		resp.List = []*coupon.CouponInfo{}
		return &resp, code.CouponUserIdentityMissing
	}

	tenantRepo := repo.NewTenantRepo()
	t := tenantRepo.FindByUserId(ctx, userID)
	if t == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// // 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			t = tenantRepo.FindByID(ctx, tid)
		}
	}
	if t == nil {
		hlog.CtxWarnf(ctx, "ListCoupon: tenant not found for user_id=%v", userID)
		resp.List = []*coupon.CouponInfo{}
		return &resp, code.CouponSuccess
	}

	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 20
	}

	tid := t.Id
	repoReq := &repo.CouponFindListReq{
		Page:     page,
		Limit:    limit,
		TenantId: &tid,
		Status:   req.Status,
	}

	result := s.couponRepo.ListCoupon(ctx, repoReq)
	if result == nil {
		resp.List = []*coupon.CouponInfo{}
		resp.Count = 0
		return &resp, code.CouponSuccess
	}

	resp.List = utils.ArrCopyPtr[coupon.CouponInfo](result.List)
	fillCouponInfos(resp.List, result.List)
	s.enrichCouponTemplates(ctx, resp.List, result.List)
	enrichCouponOwners(ctx, resp.List)
	resp.Count = result.Count
	return &resp, code.CouponSuccess
}
