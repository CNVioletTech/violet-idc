package coupon_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *CouponService) AdminListCoupon(ctx context.Context, c *app.RequestContext, req *coupon.AdminListCouponReq) (*coupon.AdminListCouponResp, int) {
	var resp coupon.AdminListCouponResp

	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 20
	}

	repoReq := &repo.CouponFindListReq{
		Page:       page,
		Limit:      limit,
		TemplateId: req.TemplateId,
		Status:     req.Status,
	}
	// user_id 在管理端可代表租户用户 ID；通过 tenant 反查 tenant_id
	if req.UserId != nil && *req.UserId > 0 {
		tenantRepo := repo.NewTenantRepo()
		t := tenantRepo.FindByUserId(ctx, *req.UserId)
		if t != nil {
			tid := t.Id
			repoReq.TenantId = &tid
		} else {
			// 找不到租户则返回空列表
			resp.List = []*coupon.CouponInfo{}
			resp.Count = 0
			return &resp, code.CouponSuccess
		}
	}

	result := s.couponRepo.FindList(ctx, repoReq)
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
