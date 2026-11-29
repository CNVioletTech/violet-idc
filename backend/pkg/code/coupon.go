package code

// Coupon 优惠券错误码 61000-61099
const (
	CouponSuccess       = 61000 // 优惠券操作成功
	CouponCreateFailed  = 61001 // 创建优惠券失败
	CouponUpdateFailed  = 61002 // 更新优惠券失败
	CouponDeleteFailed  = 61003 // 删除优惠券失败
	CouponNotFound      = 61004 // 优惠券不存在
	CouponInvalidStatus = 61005 // 优惠券状态异常
	CouponAlreadyExists = 61006 // 优惠券已存在
	CouponInvalid       = 61007 // 无效的优惠券

	CouponExpired              = 61010 // 优惠券已过期
	CouponUsed                 = 61011 // 优惠券已被使用
	CouponRevoked              = 61012 // 优惠券已作废
	CouponNotAvailable         = 61013 // 优惠券暂不可用
	CouponMinOrderNotMet       = 61014 // 未达到最低订单金额
	CouponLimitExceeded        = 61015 // 优惠券已达发放上限
	CouponNotApplicableForUser = 61016 // 优惠券不适用于当前用户/租户

	CouponTemplateNotFound       = 61030 // 优惠券模板不存在
	CouponTemplateCreateFailed   = 61031 // 创建优惠券模板失败
	CouponTemplateUpdateFailed   = 61032 // 更新优惠券模板失败
	CouponTemplateDeleteFailed   = 61033 // 删除优惠券模板失败
	CouponTemplateInvalidStatus  = 61034 // 优惠券模板状态异常
	CouponTemplateMaxUsesReached = 61035 // 优惠券模板已达发放上限
	CouponTemplateInvalidConfig  = 61036 // 优惠券模板配置不合法

	CouponGenerateFailed = 61050 // 批量生成优惠券失败
	CouponIssueFailed    = 61051 // 发放优惠券失败
	CouponRedeemFailed   = 61052 // 兑换优惠券失败
	// 定向发放时可用券池不足且补不出来（如模板有效期已过），
	// 与"达到发放上限"是两回事：复用 CouponLimitExceeded 会把运营引到 total_count 上白折腾
	CouponPoolInsufficient = 61053 // 可发放的优惠券不足

	CouponUserIdentityMissing = 61090 // 用户身份缺失
)
