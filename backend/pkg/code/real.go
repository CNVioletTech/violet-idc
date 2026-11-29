package code

// Real 实名认证错误码 41001-41099
const (
	RealAlreadyCertified  = 41001 // 已完成实名认证
	RealKycNotInitialized = 41002 // KYC未初始化
	RealKycEncryptFailed  = 41003 // KYC加密失败
	RealSubmitFailed      = 41004 // 实名提交失败
)
