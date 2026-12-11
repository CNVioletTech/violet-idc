package code

// License 授权错误码 71001-71099
const (
	LicenseReadOnly     = 71001 // 系统处于只读模式（授权异常），该操作不可用
	LicenseLimitReached = 71002 // 已达授权数量上限
	LicenseNoFeature    = 71003 // 当前授权版本不包含该功能
	LicenseInvalid      = 71004 // 授权码无效
	LicenseActivateFail = 71005 // 激活失败
	DemoReadOnlyAdmin   = 71006 // 演示站不允许修改管理员账号与密码
	LicenseUnlicensed   = 71007 // 系统尚未激活，除激活本身外的功能全部停用
)

// Update 在线更新错误码 71101-71199
const (
	UpdateInProgress           = 71101 // 升级正在进行中
	UpdateNotConfigured        = 71102 // 未配置更新服务器
	UpdateNoBackup             = 71103 // 没有可回滚的备份
	UpdateRollbackCrossVersion = 71104 // 备份程序和当前不是同一个版本线（如 2.6 回 2.5），不能在线一键回滚
)
