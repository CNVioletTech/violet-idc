package code

// Usage 用量模块错误码 61100-61199
// 对应 §2 Domain 8 (usage_records)、§4.4 后付费按量、§5.5 实时扣费、§6.11
const (
	UsageSuccess        = 61100 // 操作成功
	UsageCreateFailed   = 61101 // 创建用量记录失败
	UsageUpdateFailed   = 61102 // 更新用量记录失败
	UsageDeleteFailed   = 61103 // 删除用量记录失败
	UsageRecordNotFound = 61104 // 用量记录不存在
	UsageInvalidStatus  = 61105 // 用量记录状态异常
	UsageAlreadyBilled  = 61106 // 用量已计入账单，不可修改
	UsageAlreadyExists  = 61107 // 用量记录已存在

	// 上报 / 录入
	UsageReportFailed      = 61120 // 用量数据上报失败
	UsageReportSuccess     = 61121 // 用量数据上报成功
	InvalidMetricCode      = 61122 // 不支持的计量指标编码
	InvalidUsagePeriod     = 61123 // 用量周期无效（开始时间 >= 结束时间或解析失败）
	InvalidUsageValue      = 61124 // 用量值无效（必须 > 0）
	InvalidUsageUnit       = 61125 // 用量单位缺失
	InvalidServiceInstance = 61126 // 服务实例不存在或无权限
	InvalidAggregationType = 61127 // 不支持的聚合类型 (sum/max/avg/p95)

	// 计费 / 实时扣费
	UsageBillingNotFound    = 61140 // 计价快照不存在，无法计费
	UsageBillingFailed      = 61141 // 用量计费失败
	UsageDeductInsufficient = 61142 // 余额不足，实时扣费失败
	UsageDeductFailed       = 61143 // 实时扣费失败
	UsageRecalculateFailed  = 61144 // 重新计算用量费用失败

	// 查询 / 聚合
	UsageQuerySuccess     = 61160 // 用量查询成功
	UsageSummaryFailed    = 61161 // 用量汇总失败
	UsageInvalidDateRange = 61162 // 用量时间区间无效
)
