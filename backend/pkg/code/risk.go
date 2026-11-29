package code

// Risk 风控错误码 68000-68099
const (
	RiskBlacklisted          = 68001 // 命中风控黑名单，操作被拒绝
	RiskTooManyRegistrations = 68002 // 同 IP 注册过于频繁
)
