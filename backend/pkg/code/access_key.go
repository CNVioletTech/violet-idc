package code

// AccessKey 客户访问密钥（商业版）错误码 72600-72639
const (
	AccessKeyNotFound          = 72601 // 访问密钥不存在
	AccessKeyLimitReached      = 72602 // 密钥数量已达上限
	AccessKeyScopeInvalid      = 72603 // 权限范围不合法
	AccessKeyScopeExceedsRole  = 72604 // 不能授予超过自己权限的范围
	AccessKeyIPInvalid         = 72605 // 来源 IP 格式不对
	AccessKeyRemarkTooLong     = 72606 // 备注太长
	AccessKeyNotOwner          = 72607 // 只能管理自己创建的密钥
	AccessKeySaveFailed        = 72608 // 保存失败
	AccessKeyIdentityMissing   = 72609 // 用户身份缺失
	AccessKeyDisabledByAdmin   = 72610 // 已被平台停用，客户不能自行启用
	AccessKeySettingsInvalid   = 72611 // 设置取值不合法
	AccessKeyIPListTooLong     = 72612 // 来源 IP 条目太多
	AccessKeyConsoleURLInvalid = 72613 // 下游控制台域名格式不对
	AccessKeyResellerKeyLocked = 72614 // 代理商供货密钥请在代理商中心管理
)
