package coupon_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *CouponService) AdminListCouponTemplate(ctx context.Context, c *app.RequestContext, req *coupon.AdminListCouponTemplateReq) (*coupon.AdminListCouponTemplateResp, int) {
	var resp coupon.AdminListCouponTemplateResp

	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 20
	}

	repoReq := &repo.CouponTemplateFindListReq{
		Page:   page,
		Limit:  limit,
		Name:   req.Name,
		Status: req.Status,
	}

	// 字段对齐：HTTP 层的 coupon_type 是数值，DB 的 type 是字符串，名字和类型都对不上，
	// 必须显式转换后再挂到 repoReq.Type，否则筛选条件会被静默丢弃、返回全量。
	// 生成的 FindList 对 type 用的是 ILIKE '%x%'，现有四个取值互不为子串，够用；
	// 将来若出现 credit_bonus 这类含前缀的新类型，需要改成精确匹配。
	if req.CouponType != nil && *req.CouponType > 0 {
		typeStr, ok := couponTypeName(*req.CouponType)
		if !ok {
			// 未知类型：语义上等价于“没有任何模板匹配”，返回空列表而不是忽略筛选
			resp.List = []*coupon.CouponTemplateInfo{}
			resp.Count = 0
			return &resp, code.CouponSuccess
		}
		repoReq.Type = &typeStr
	}

	result := s.couponRepo.AdminListCouponTemplate(ctx, repoReq)
	if result == nil {
		resp.List = []*coupon.CouponTemplateInfo{}
		resp.Count = 0
		return &resp, code.CouponSuccess
	}

	resp.List = make([]*coupon.CouponTemplateInfo, 0, len(result.List))
	for i := range result.List {
		resp.List = append(resp.List, toCouponTemplateInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return &resp, code.CouponSuccess
}
