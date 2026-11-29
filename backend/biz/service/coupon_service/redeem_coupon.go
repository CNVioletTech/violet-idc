package coupon_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// RedeemCoupon 用户兑换优惠券：
//   - 校验券码存在
//   - 校验状态/过期/作废
//   - 若券已归属租户，必须与当前用户租户一致
//   - 归属当前租户并标记 used；orderID/discount 这里仅做占位（实际下单时由订单服务回填）
func (s *CouponService) RedeemCoupon(ctx context.Context, c *app.RequestContext, req *coupon.RedeemCouponReq) (*coupon.CommonResp, int) {
	var resp coupon.CommonResp
	if req.GetCouponCode() == "" {
		return &resp, code.CouponInvalid
	}

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		return &resp, code.CouponUserIdentityMissing
	}

	tenantRepo := repo.NewTenantRepo()
	t := tenantRepo.FindByUserId(ctx, userID)
	if t == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			t = tenantRepo.FindByID(ctx, tid)
		}
	}
	if t == nil {
		return &resp, code.CouponUserIdentityMissing
	}

	// 渠道码也能在这里「兑换」：绑定渠道 + 发一张券到「我的优惠券」。
	// 绑不上的原因（老客户 / 已有推荐来源 / 已绑别的码）原样回给用户。
	if handled, ret := redeemChannelCode(ctx, t.Id, req.GetCouponCode()); handled {
		return &resp, ret
	}

	cp := s.couponRepo.FindByCode(ctx, req.GetCouponCode())
	if cp == nil {
		hlog.CtxWarnf(ctx, "RedeemCoupon: not found, code=%s", req.GetCouponCode())
		return &resp, code.CouponNotFound
	}

	switch cp.Status {
	case 2:
		return &resp, code.CouponUsed
	case 3:
		return &resp, code.CouponExpired
	case 4:
		return &resp, code.CouponRevoked
	}

	if cp.ValidTo.ToTime().Before(time.Now()) {
		return &resp, code.CouponExpired
	}

	// 已归属其他租户的券不能由当前用户兑换
	if int64(cp.TenantId) != 0 && int64(cp.TenantId) != t.Id {
		return &resp, code.CouponNotApplicableForUser
	}

	// 未归属：归属为当前租户即可。
	//
	// 这里只做"领取/绑定到租户"，绝不能把券置为已使用(status=2)：真正的核销
	// 发生在下单支付时（pay_order 在支付事务内原子 1→2）。此前这里直接置 2，
	// 而下单评估要求 status=1，导致用户一"兑换"券就作废、下单再也用不了。
	if int64(cp.TenantId) == 0 {
		if !s.couponRepo.AdminIssueCoupon(ctx, cp.Id, t.Id) {
			hlog.CtxErrorf(ctx, "RedeemCoupon: assign failed, coupon_id=%v", cp.Id)
			return &resp, code.CouponRedeemFailed
		}
	}
	// 已归属当前租户则为幂等成功（券保持 status=1 可用）。

	return &resp, code.CouponSuccess
}
