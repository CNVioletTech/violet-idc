package code

// Health 客户健康分错误码 66900-66999（阶段 D）
const (
	HealthSuccess        = 66900 // 健康分操作成功
	HealthTenantNotFound = 66901 // 租户不存在
	HealthFollowUpFailed = 66902 // 创建回访工单失败
)
