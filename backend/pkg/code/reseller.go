package code

// Reseller 分销代理错误码 66400-66499
const (
	ResellerSuccess             = 66400 // 代理操作成功
	ResellerNotFound            = 66401 // 代理不存在
	ResellerAlreadyApplied      = 66402 // 已提交过申请
	ResellerApplyFailed         = 66403 // 提交申请失败
	ResellerNotApproved         = 66404 // 代理未通过审核
	ResellerLevelNotFound       = 66405 // 代理等级不存在
	ResellerLevelSaveFailed     = 66406 // 保存代理等级失败
	ResellerApiKeyLimit         = 66407 // API 密钥数量已达上限
	ResellerApiKeyNotFound      = 66408 // API 密钥不存在
	ResellerUserIdentityMissing = 66490 // 用户身份缺失
)
