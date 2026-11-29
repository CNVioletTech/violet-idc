package coupon_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// couponValidTimeLayouts 与 repo 层 parseTimeFlexible 保持一致，避免同一个前端串在两处解析结果不同
var couponValidTimeLayouts = []string{
	"2006-01-02 15:04:05",
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// parseCouponValidTime 解析 HTTP 层的 valid_start/valid_end。
//
// 必须显式解析：utils.Copy 按字段名配对，HTTP 的 valid_start/valid_end 和 DB 的
// valid_from/valid_to 名字对不上会被静默丢弃，而发券时模板没有有效期就落到
// AdminGenerateCoupon 的「默认 10 年」分支 —— 限时券变成十年券是资损。
//
// 空串按“没填”处理（落库 NULL）；非空但格式非法返回 ok=false，由调用方报错，
// 绝不能忽略后当作“不限期”继续发券。
// 用本地时区解析：运营在后台填的是本地墙上时间。
func parseCouponValidTime(s string) (types.ZeroNullJsonTime, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return types.ZeroNullJsonTime{}, true
	}
	for _, layout := range couponValidTimeLayouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return types.ZeroNullJsonTime(t), true
		}
	}
	return types.ZeroNullJsonTime{}, false
}

// applyCouponValidity 按 validity_type 收敛有效期配置。
//
// coupon_templates 表没有 validity_type 列，也不需要加：固定区间存 valid_from/valid_to、
// 领取后 N 天存 valid_days，类型可以从这两组列反推。多存一列反而会出现
// 「类型写着固定区间、列里却只有天数」的自相矛盾状态。
//
// 这里做的是把"声明的类型"和"实际填的列"对齐并互斥清理，同时补上以前缺的必填校验：
// 之前选了固定区间却不填区间照样返回成功，发券时落到 AdminGenerateCoupon 的默认十年分支，
// 限时券变成十年券是实打实的资损。
func applyCouponValidity(ctx context.Context, tpl *entity.CouponTemplate, validityType int32) int {
	switch validityType {
	case couponValidityFixedRange:
		from, to := tpl.ValidFrom.ToTime(), tpl.ValidTo.ToTime()
		if from.IsZero() || to.IsZero() {
			hlog.CtxWarnf(ctx, "coupon template: validity_type=1 需要同时给出 valid_start/valid_end")
			return code.CouponTemplateInvalidConfig
		}
		if !to.After(from) {
			hlog.CtxWarnf(ctx, "coupon template: valid_end 必须晚于 valid_start")
			return code.CouponTemplateInvalidConfig
		}
		tpl.ValidDays = 0
	case couponValidityAfterClaim:
		if int(tpl.ValidDays) <= 0 {
			hlog.CtxWarnf(ctx, "coupon template: validity_type=2 需要给出正数 validity_days")
			return code.CouponTemplateInvalidConfig
		}
		tpl.ValidFrom = types.ZeroNullJsonTime{}
		tpl.ValidTo = types.ZeroNullJsonTime{}
	default:
		hlog.CtxWarnf(ctx, "coupon template: 不支持的 validity_type=%d（1 固定区间 / 2 领取后N天）", validityType)
		return code.CouponTemplateInvalidConfig
	}
	return code.CouponSuccess
}

// normalizeCouponCap 规整 max_discount_amount，返回 (待写入的值, 是否合法)。
//
// 这个值会参与下单时的折扣封顶计算，落库前必须确认解析得出来：
// 存一个解析不了的串等于悄悄没有上限，比直接报错危险得多。
// nil 表示调用方没传（不动原值）；空串和 0 都表示"不封顶"，统一收敛成空串好让保留键被删掉。
func normalizeCouponCap(v *string) (*string, bool) {
	if v == nil {
		return nil, true
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return v, true
	}
	d, err := money.ParseStrict(s)
	if err != nil {
		return nil, false
	}
	if !d.IsPositive() {
		return utils.Ptr(""), true
	}
	return utils.Ptr(money.Format(d)), true
}

// couponTypeToString 把 coupon_type 数值映射到 entity.type 字段使用的字符串
//
//	1 满减 → discount_amount
//	2 折扣 → discount_rate
//	3 固定金额 → credit
//	4 免费试用 → free_trial
func couponTypeToString(t int32) string {
	if name, ok := couponTypeName(t); ok {
		return name
	}
	return "discount_amount"
}

// couponTypeName 同上，但对未知取值返回 false，供筛选场景区分“无效类型”与“默认类型”
func couponTypeName(t int32) (string, bool) {
	switch t {
	case 1:
		return "discount_amount", true
	case 2:
		return "discount_rate", true
	case 3:
		return "credit", true
	case 4:
		return "free_trial", true
	default:
		return "", false
	}
}

func (s *CouponService) AdminCreateCouponTemplate(ctx context.Context, c *app.RequestContext, req *coupon.AdminCreateCouponTemplateReq) (*coupon.CommonResp, int) {
	var resp coupon.CommonResp

	if req.GetName() == "" || req.GetDiscountValue() == "" {
		hlog.CtxWarnf(ctx, "AdminCreateCouponTemplate: invalid params")
		return &resp, code.CouponTemplateInvalidConfig
	}

	tpl := utils.Copy[entity.CouponTemplate](req)
	if tpl == nil {
		return &resp, code.CouponTemplateCreateFailed
	}
	// 字段对齐：HTTP 层使用 coupon_type/discount_value，DB 用 type/value
	tpl.Type = couponTypeToString(req.GetCouponType())
	tpl.Value = req.GetDiscountValue()
	// 字段对齐：HTTP 层使用 valid_start/valid_end，DB 用 valid_from/valid_to
	validFrom, fromOK := parseCouponValidTime(req.GetValidStart())
	if !fromOK {
		hlog.CtxWarnf(ctx, "AdminCreateCouponTemplate: invalid valid_start=%q", req.GetValidStart())
		return &resp, code.CouponTemplateInvalidConfig
	}
	validTo, toOK := parseCouponValidTime(req.GetValidEnd())
	if !toOK {
		hlog.CtxWarnf(ctx, "AdminCreateCouponTemplate: invalid valid_end=%q", req.GetValidEnd())
		return &resp, code.CouponTemplateInvalidConfig
	}
	tpl.ValidFrom = validFrom
	tpl.ValidTo = validTo
	if req.MinOrderAmount != nil && *req.MinOrderAmount != "" {
		tpl.MinOrderAmount = *req.MinOrderAmount
	}
	if tpl.MinOrderAmount == "" {
		tpl.MinOrderAmount = "0"
	}
	if req.PerUserLimit != nil {
		tpl.MaxUsesPerUser = int(*req.PerUserLimit)
	} else if tpl.MaxUsesPerUser == 0 {
		tpl.MaxUsesPerUser = 1
	}
	if req.TotalCount != nil {
		// -1 表示不限：DB 中 max_uses_total=0 表示不限
		if *req.TotalCount > 0 {
			tpl.MaxUsesTotal = int(*req.TotalCount)
		} else {
			tpl.MaxUsesTotal = 0
		}
	}
	if req.ValidityDays != nil && *req.ValidityDays > 0 {
		tpl.ValidDays = zeronull.Int4(*req.ValidityDays)
	}
	// validity_type 决定用哪组有效期列，两组互斥
	if errCode := applyCouponValidity(ctx, tpl, req.GetValidityType()); errCode != code.CouponSuccess {
		return &resp, errCode
	}

	if req.Status != nil {
		tpl.Status = int16(*req.Status)
	} else if tpl.Status == 0 {
		tpl.Status = 1
	}
	tpl.ApplicableProducts = req.GetApplicableProducts()
	tpl.ApplicableCategories = req.GetApplicableCategories()

	// code/currency/description/max_discount_amount 表里没有列，落 extra JSONB。
	// utils.Copy 之前把它们静默丢了：运营填完看到"操作成功"，值却不存在。
	maxDiscount, capOK := normalizeCouponCap(req.MaxDiscountAmount)
	if !capOK {
		hlog.CtxWarnf(ctx, "AdminCreateCouponTemplate: invalid max_discount_amount=%q", req.GetMaxDiscountAmount())
		return &resp, code.CouponTemplateInvalidConfig
	}
	// 调用方自带的 extra 先落盘，保留键再覆盖上去，避免用户键把业务键顶掉
	if ex := req.GetExtra(); ex != nil {
		tpl.Extra = ex.AsMap()
	}
	tpl.PatchExtra(entity.CouponTemplateExtraPatch{
		Code:              utils.Ptr(req.GetCode()),
		Currency:          req.Currency,
		Description:       req.Description,
		MaxDiscountAmount: maxDiscount,
	})

	ok := s.couponRepo.AdminCreateCouponTemplate(ctx, tpl)
	if !ok {
		hlog.CtxErrorf(ctx, "AdminCreateCouponTemplate: db create failed")
		return &resp, code.CouponTemplateCreateFailed
	}
	utils.SetCreatedID(c, tpl.Id)
	return &resp, code.CouponSuccess
}
