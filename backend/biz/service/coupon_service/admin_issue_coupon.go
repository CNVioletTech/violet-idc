package coupon_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminIssueCoupon 将一批未归属的优惠券分配给指定用户/租户。
//
// 实现说明：
//   - req.Id 为模板 ID；从该模板下未归属的优惠券池里按需分配。
//   - req.UserIds 列表中的每个 user_id 通过 tenant 仓储反查其所在租户。
//   - count_per_user 为每个用户发放的张数（默认 1）。
//   - 券池不足时就地补生成：运营点"定向发放"表达的就是"给这些人发券"，
//     要求先去"批量发券"预生成一批是个界面上完全没有提示的前置依赖。
func (s *CouponService) AdminIssueCoupon(ctx context.Context, c *app.RequestContext, req *coupon.AdminIssueCouponReq) (*coupon.CommonResp, int) {
	var resp coupon.CommonResp
	if req.Id <= 0 || len(req.UserIds) == 0 {
		return &resp, code.CouponTemplateInvalidConfig
	}

	tpl := s.couponRepo.AdminFindCouponTemplate(ctx, req.Id)
	if tpl == nil {
		return &resp, code.CouponTemplateNotFound
	}

	perUser := int32(1)
	if req.CountPerUser != nil && *req.CountPerUser > 0 {
		perUser = *req.CountPerUser
	}
	totalNeed := int(int32(len(req.UserIds)) * perUser)

	// 拉取该模板下未归属、未过期、状态=可用的券池
	pool := s.couponRepo.FindUnassignedCoupons(ctx, req.Id, totalNeed)
	if len(pool) < totalNeed {
		shortfall := totalNeed - len(pool)
		hlog.CtxInfof(ctx, "AdminIssueCoupon: pool short by %d, auto generating, template_id=%v", shortfall, req.Id)

		// 停用的模板不该再往外扩券池
		if tpl.Status != couponTemplateStatusEnabled {
			return &resp, code.CouponTemplateInvalidStatus
		}
		// max_uses_total=0 表示不限；只有补生成真的会顶穿模板上限，才是"已达发放上限"
		if tpl.MaxUsesTotal > 0 && tpl.IssuedCount+shortfall > tpl.MaxUsesTotal {
			hlog.CtxWarnf(ctx, "AdminIssueCoupon: limit exceeded, issued=%d, need=%d, max=%d",
				tpl.IssuedCount, shortfall, tpl.MaxUsesTotal)
			return &resp, code.CouponLimitExceeded
		}

		codes := make([]string, 0, shortfall)
		for i := 0; i < shortfall; i++ {
			codes = append(codes, generateCouponCode(""))
		}
		if !s.couponRepo.AdminGenerateCoupon(ctx, tpl, codes) {
			hlog.CtxErrorf(ctx, "AdminIssueCoupon: auto generate failed, template_id=%v, count=%d", req.Id, shortfall)
			return &resp, code.CouponGenerateFailed
		}

		pool = s.couponRepo.FindUnassignedCoupons(ctx, req.Id, totalNeed)
		if len(pool) < totalNeed {
			// 补生成成功了却仍然捞不满，通常是模板 valid_to 已经过去（新券一落库就是过期的）。
			// 这跟"发放上限"没关系，必须用独立错误码，否则运营只会去调 total_count
			hlog.CtxWarnf(ctx, "AdminIssueCoupon: still insufficient after generate, need=%d, have=%d, template_id=%v",
				totalNeed, len(pool), req.Id)
			return &resp, code.CouponPoolInsufficient
		}
	}

	tenantRepo := repo.NewTenantRepo()
	cursor := 0
	for _, userID := range req.UserIds {
		t := tenantRepo.FindByUserId(ctx, userID)
		if t == nil {
			hlog.CtxWarnf(ctx, "AdminIssueCoupon: tenant not found for user_id=%v", userID)
			return &resp, code.CouponIssueFailed
		}
		for i := int32(0); i < perUser; i++ {
			cid := pool[cursor].Id
			cursor++
			if !s.couponRepo.AdminIssueCoupon(ctx, cid, t.Id) {
				hlog.CtxErrorf(ctx, "AdminIssueCoupon: assign failed, coupon_id=%v, tenant_id=%v", cid, t.Id)
				return &resp, code.CouponIssueFailed
			}
		}
	}
	return &resp, code.CouponSuccess
}
