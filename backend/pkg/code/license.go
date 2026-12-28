package code

// License 授权错误码 71001-71099
//
// 71001（全站只读）、71002（租户数量上限）、71007（没激活就拦）在 2.6.3.0 随「授权只管在线更新和收费插件」
// 一起去掉了，这三个码值不要再拿来用（老页面还认得它们的老含义）。
const (
	LicenseNoFeature    = 71003 // 收费插件没有可用的授权（授权不可用，或授权里没有它），不能启用
	LicenseInvalid      = 71004 // 授权码无效
	LicenseActivateFail = 71005 // 激活失败
	DemoReadOnlyAdmin   = 71006 // 演示站不允许这项管理操作
	// LicenseCheckRejected 立即验证时授权服务器明确拒绝了这份授权（吊销、到期、域名不符……），
	// 不是请求参数错误（第四批 6）。message = 「授权验证没通过：」+ 服务器原话。
	LicenseCheckRejected = 71008
	// LicenseServerUnreachable 激活 / 立即验证时连不上授权服务器（网络不通、对端 5xx 或返回的不是 JSON、
	// 下发的证书验签不过）。只回文案，原始错误进日志（2.6.3.1 120-1）。
	LicenseServerUnreachable = 71009
	// LicenseNotReady 本站这边还验证不了：没激活就点立即验证、没配授权服务器地址或本站域名。
	// message = 文案 +「：」+ 原因（说清该改哪儿）（2.6.3.1 120-1）。
	LicenseNotReady = 71010
)

// Update 在线更新错误码 71101-71199
const (
	UpdateInProgress           = 71101 // 升级正在进行中
	UpdateNotConfigured        = 71102 // 未配置更新服务器
	UpdateNoBackup             = 71103 // 没有可回滚的备份
	UpdateRollbackCrossVersion = 71104 // 备份程序和当前不是同一个版本线（如 2.6 回 2.5），不能在线一键回滚
	// UpdateRollbackImageNewer Docker 部署：镜像里的程序比备份新，镜像里的入口脚本又是老的（不认回滚标记），
	// 后台回滚后容器一重启就会换回新版，所以直接拒绝。message = 文案 +「：」+ 两个版本号（2.6.3.4 rel-01）。
	UpdateRollbackImageNewer = 71105
)
