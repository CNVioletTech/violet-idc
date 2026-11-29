package code

// Pricing 计价管理错误码 60300-60399
const (
	PricingSuccess = 60300 // 计价操作成功

	// 计价方案 60301-60329
	PricingPlanNotFound     = 60301 // 计价方案不存在
	PricingPlanCreateFailed = 60302 // 创建计价方案失败
	PricingPlanUpdateFailed = 60303 // 更新计价方案失败
	PricingPlanDeleteFailed = 60304 // 删除计价方案失败
	PricingPlanInactive     = 60305 // 计价方案未启用

	// 计价项 60330-60349
	PricingItemNotFound        = 60330 // 计价项不存在
	PricingItemBatchSaveFailed = 60331 // 批量保存计价项失败

	// 阶梯定价 60350-60369
	PricingTierNotFound        = 60350 // 阶梯定价不存在
	PricingTierBatchSaveFailed = 60351 // 批量保存阶梯定价失败
	TierOverlap                = 60352 // 阶梯区间重叠

	// 价格计算 60370-60399
	PricingCalcFailed   = 60370 // 价格计算失败
	InvalidPricingModel = 60371 // 不支持的计价模型
	SpecRequired        = 60372 // 必填规格缺失
	ExchangeRateMissing = 60373 // 币种缺少可用汇率
)
