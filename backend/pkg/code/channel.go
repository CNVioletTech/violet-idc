package code

// Channel 渠道码 / 平台级只读 API 错误码 71500-71599
const (
	ChannelSuccess             = 71500 // 渠道操作成功
	ChannelCodeInvalid         = 71501 // 渠道码格式不对
	ChannelCodeExists          = 71502 // 渠道码已存在
	ChannelCodeConflict        = 71503 // 与现有优惠券码 / 推广码重名
	ChannelCodeNotFound        = 71504 // 渠道码不存在
	ChannelCodeDisabled        = 71505 // 渠道码已停用
	ChannelAlreadyBound        = 71506 // 已绑定过别的渠道码
	ChannelHasReferrer         = 71507 // 已有推荐来源（推广人），不能再绑渠道码
	ChannelNewCustomerOnly     = 71508 // 仅限新客户（已有已支付订单）
	ChannelCodeInUse           = 71509 // 已有租户绑定，不能删除（可停用）
	ChannelCouponTemplateBad   = 71510 // 优惠券模板不存在或已停用
	ChannelDateRangeInvalid    = 71511 // 日期格式错误或区间超过 90 天
	ChannelSaveFailed          = 71512 // 保存失败
	PlatformKeyNotFound        = 71520 // 平台 API Key 不存在
	PlatformKeyScopeInvalid    = 71521 // 权限范围不合法
	PlatformKeyRevoked         = 71522 // Key 已吊销
	ChannelUserIdentityMissing = 71590 // 用户身份缺失
)
