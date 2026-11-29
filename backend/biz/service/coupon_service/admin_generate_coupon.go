package coupon_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"

	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// generateCouponCode 生成 16 字符 hex 券码（可选前缀 + 16），保证唯一性由 DB 约束兜底
func generateCouponCode(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		// 极不可能失败：返回零字节也能让 DB 唯一约束去重，业务侧可重试
		return prefix + "00000000000000000000"
	}
	code := strings.ToUpper(hex.EncodeToString(buf))
	if prefix == "" {
		return code
	}
	return strings.ToUpper(prefix) + "-" + code
}

func (s *CouponService) AdminGenerateCoupon(ctx context.Context, c *app.RequestContext, req *coupon.AdminGenerateCouponReq) (*coupon.CommonResp, int) {
	var resp coupon.CommonResp
	if req.Id <= 0 || req.Count <= 0 {
		return &resp, code.CouponTemplateInvalidConfig
	}

	tpl := s.couponRepo.AdminFindCouponTemplate(ctx, req.Id)
	if tpl == nil {
		hlog.CtxWarnf(ctx, "AdminGenerateCoupon: template not found, id=%v", req.Id)
		return &resp, code.CouponTemplateNotFound
	}
	if tpl.Status != couponTemplateStatusEnabled {
		return &resp, code.CouponTemplateInvalidStatus
	}
	// 上限校验：max_uses_total=0 表示不限
	if tpl.MaxUsesTotal > 0 && tpl.IssuedCount+int(req.Count) > tpl.MaxUsesTotal {
		hlog.CtxWarnf(ctx, "AdminGenerateCoupon: limit exceeded, issued=%d, count=%d, max=%d",
			tpl.IssuedCount, req.Count, tpl.MaxUsesTotal)
		return &resp, code.CouponLimitExceeded
	}

	prefix := ""
	if req.Prefix != nil {
		prefix = *req.Prefix
	}

	codes := make([]string, 0, req.Count)
	for i := int32(0); i < req.Count; i++ {
		codes = append(codes, generateCouponCode(prefix))
	}

	ok := s.couponRepo.AdminGenerateCoupon(ctx, tpl, codes)
	if !ok {
		hlog.CtxErrorf(ctx, "AdminGenerateCoupon: batch insert failed, template_id=%v", req.Id)
		return &resp, code.CouponGenerateFailed
	}
	return &resp, code.CouponSuccess
}
