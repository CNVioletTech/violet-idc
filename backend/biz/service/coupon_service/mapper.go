package coupon_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/model/repo"

	"google.golang.org/protobuf/types/known/structpb"
)

const couponTimeLayout = "2006-01-02 15:04:05"

// 有效期类型（HTTP 层 validity_type 的取值）。
// DB 里没有这一列，也不需要：固定区间存 valid_from/valid_to，领取后 N 天存 valid_days，
// 两组列互斥，类型可以反推。存一份冗余的类型列反而会出现"类型说固定区间、列里却只有天数"的自相矛盾状态。
const (
	couponValidityFixedRange = int32(1) // 固定区间
	couponValidityAfterClaim = int32(2) // 领取后 N 天
)

// 模板状态（coupon_templates.status）
const couponTemplateStatusEnabled = 1

// couponTypeToInt 是 couponTypeToString 的逆映射。
// 未知类型返回 0：前端拿到 0 会原样显示 type 字符串，比猜一个错的数值好。
func couponTypeToInt(s string) int32 {
	switch s {
	case "discount_amount":
		return 1
	case "discount_rate":
		return 2
	case "credit":
		return 3
	case "free_trial":
		return 4
	default:
		return 0
	}
}

// toCouponTemplateInfo 把实体映射成模板列表的返回结构。
//
// 不能用 utils.ArrCopyPtr：这两个结构几乎处处对不上 ——
// type→coupon_type（名字和类型都不同）、value→discount_value、
// max_uses_total→total_count、max_uses_per_user→per_user_limit、
// valid_from/valid_to→valid_start/valid_end（还要格式化成字符串），
// 连同名的 issued_count/used_count 也因为 int 与 int32 不同而拷不过去。
// 实测泛型拷贝的结果是「类型恒为 0、优惠值恒为空」，前端的类型列压根显示不出来。
func toCouponTemplateInfo(t *entity.CouponTemplate) *coupon.CouponTemplateInfo {
	if t == nil {
		return nil
	}
	extra := t.ExtraFields()
	info := &coupon.CouponTemplateInfo{
		Id:             t.Id,
		Name:           t.Name,
		CouponType:     couponTypeToInt(t.Type),
		DiscountValue:  t.Value,
		MinOrderAmount: t.MinOrderAmount,
		// max_uses_total=0 在 DB 里表示"不限"，请求侧用 -1 表达同一含义，这里跟请求侧对齐
		TotalCount:           unlimitedIfZero(t.MaxUsesTotal),
		IssuedCount:          int32(t.IssuedCount),
		UsedCount:            int32(t.UsedCount),
		PerUserLimit:         int32(t.MaxUsesPerUser),
		ValidityDays:         int32(t.ValidDays),
		ValidStart:           fmtCouponTime(t.ValidFrom.ToTime()),
		ValidEnd:             fmtCouponTime(t.ValidTo.ToTime()),
		ValidityType:         couponValidityTypeOf(t),
		Status:               int32(t.Status),
		ApplicableProducts:   toStructpb(t.ApplicableProducts),
		ApplicableCategories: toStructpb(t.ApplicableCategories),
		Extra:                toStructpb(t.Extra),
		// 表里没有这四列，值来自 extra JSONB（见 entity.CouponTemplate.ExtraFields）
		Code:              extra.Code,
		Currency:          extra.Currency,
		Description:       extra.Description,
		MaxDiscountAmount: extra.MaxDiscountAmount,
		CreatedAt:         fmtCouponTime(t.CreatedAt.ToTime()),
		UpdatedAt:         fmtCouponTime(t.UpdatedAt.ToTime()),
	}
	return info
}

// couponValidityTypeOf 从两组有效期列反推类型；两组都没填时返回 0 表示未配置
func couponValidityTypeOf(t *entity.CouponTemplate) int32 {
	if int(t.ValidDays) > 0 {
		return couponValidityAfterClaim
	}
	if !t.ValidFrom.ToTime().IsZero() || !t.ValidTo.ToTime().IsZero() {
		return couponValidityFixedRange
	}
	return 0
}

func unlimitedIfZero(v int) int32 {
	if v <= 0 {
		return -1
	}
	return int32(v)
}

// fmtCouponTime 空时间返回空串，让前端显示"—"而不是 0001-01-01
func fmtCouponTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(couponTimeLayout)
}

// toStructpb 把 jsonb 列（运行时是 map / JSON 串 / nil）转成 protobuf Struct。
// 顶层不是 JSON 对象（比如存的是数组）时返回 nil —— Struct 只能表达对象，
// 硬塞会 panic，返回 nil 至少不会把整个列表接口打挂。
func toStructpb(v any) *structpb.Struct {
	m := (&entity.CouponTemplate{Extra: v}).ExtraMap()
	if len(m) == 0 {
		return nil
	}
	s, err := structpb.NewStruct(m)
	if err != nil {
		return nil
	}
	return s
}

// fillCouponInfos 回填 utils.ArrCopyPtr 拷不过去的已发放优惠券字段。
//
// code→coupon_code、valid_from→valid_start、valid_to→valid_end、
// order_id→used_order_id 四对名字都不同，泛型拷贝按字段名配对一个都填不了。
// 实测库里 valid_from/valid_to 有值而接口返回空串，前端「我的优惠券」
// 每张券的有效期都显示为空，用户判断不了券什么时候过期。
//
// template_name / coupon_type / discount_value 等要连 coupon_templates 才拿得到，
// 不属于本函数职责（见 enrichCouponTemplates）。
func fillCouponInfos(infos []*coupon.CouponInfo, src []entity.Coupon) {
	if len(infos) != len(src) {
		return
	}
	for i, info := range infos {
		if info == nil {
			continue
		}
		row := &src[i]
		info.CouponCode = row.Code
		info.ValidStart = fmtCouponTime(row.ValidFrom.ToTime())
		info.ValidEnd = fmtCouponTime(row.ValidTo.ToTime())
		info.UsedOrderId = int64(row.OrderId)
	}
}

// enrichCouponTemplates 补齐只存在于模板上的展示字段。
//
// coupons 表只有券码/状态/有效期，名称、类型、优惠值都在 coupon_templates 上。
// 这不是拷贝丢失而是缺关联查询，但结果一样：前端「我的优惠券」的名称列与优惠列
// 恒为 '-'，用户看不出手上这张券能省多少钱、是满减还是打折。
//
// 整页 template_id 收集去重后一次 = ANY(?) 取回（见 repo.FindByIDs），SQL 条数固定为 1。
// 原来是「去重后逐个 FindByID」：去重的上限就是这一页的行数，券按活动分散时
// 一次也复用不上，实测 50 行 / 40 个模板 = 40 条查询。
func (s *CouponService) enrichCouponTemplates(ctx context.Context, infos []*coupon.CouponInfo, src []entity.Coupon) {
	if len(infos) != len(src) {
		return
	}
	ids := make([]int64, 0, len(src))
	for i := range src {
		ids = append(ids, src[i].TemplateId)
	}
	templates := s.couponTemplateRepo.FindByIDs(ctx, ids)
	for i, info := range infos {
		if info == nil || src[i].TemplateId <= 0 {
			continue
		}
		t := templates[src[i].TemplateId]
		// 模板被硬删时这一行保持原样，不影响同页其它券
		if t == nil {
			continue
		}
		info.TemplateName = t.Name
		info.CouponType = couponTypeToInt(t.Type)
		info.DiscountValue = t.Value
		info.MinOrderAmount = t.MinOrderAmount
		// 表里没有这一列，值在模板的 extra JSONB 里（同 toCouponTemplateInfo）
		info.MaxDiscountAmount = t.ExtraFields().MaxDiscountAmount
	}
}

// enrichCouponOwners 补齐管理端券列表的持有人。
//
// coupons 只有 tenant_id，管理端「已发放优惠券」里持有人列恒为空，
// 运营核对"这张券发给谁了"只能拿 tenant_id 去别的页面查。
// 归属用户经 tenants.user_id 反查（coupons 没有 user_id 列）。
// CouponInfo 没有 tenant_name 字段，所以只回填 user_id / username。
// 整页只多一次查询，见 repo.EnrichTenantIdentity。
func enrichCouponOwners(ctx context.Context, infos []*coupon.CouponInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *coupon.CouponInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *coupon.CouponInfo, id repo.TenantIdentity) {
			i.UserId = id.UserId
			i.Username = id.Username
		})
}
