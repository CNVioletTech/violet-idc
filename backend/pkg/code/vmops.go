package code

// VMOps 实例自助操作错误码 68200-68299
const (
	VMNotProvisioned   = 68201 // 实例尚未开通远端资源
	VMPowerUnsupported = 68202 // 该资源的开通渠道不支持自助电源操作
	VMPowerFailed      = 68203 // 电源操作执行失败
	VMStatusFailed     = 68204 // 远端状态查询失败
	VMInvalidAction    = 68205 // 非法的电源动作
	VMNotRunnable      = 68206 // 实例当前状态不允许该操作
	VMOpUnsupported    = 68207 // 该资源的开通渠道不支持此操作
	VMOpFailed         = 68208 // 操作执行失败
)

// 接入点错误码
const (
	EndpointInUse = 68210 // 接入点仍被存活实例引用，不能删除
)

// VM 进阶操作错误码
const (
	VMFeatureUnsupported   = 68226 // 该资源的开通渠道不支持此功能（68207/68208 原被 VMOp* 占用，文案会串）
	VMSnapshotLimit        = 68227 // 快照数量已达上限
	VMBackupLimit          = 68209 // 备份数量已达上限
	VMIPLimit              = 68211 // 附加 IP 数量已达上限
	VMPrimaryIPLocked      = 68212 // 主 IP 不能解绑
	VMBackupNotFound       = 68213 // 备份不存在或不属于该实例
	VMImageNotAllowed      = 68214 // 镜像不在该实例可选范围内
	VMInvalidIP            = 68215 // IP / 网关 / 掩码位数非法
	VMActionNotFound       = 68216 // 插件自定义动作不存在或当前不可用
	VMNotPending           = 68217 // 仅待开通的实例可手工激活
	TransferTenantInvalid  = 68218 // 目标租户不存在或已冻结
	HostUpdateFailed       = 68219 // 主机信息保存失败
	ProvisionRetryBusy     = 68223 // 已有开通任务在执行中
	BillingPatchInvalid    = 68224 // 到期时间/续费金额/付款周期格式非法
	VMSyncFailed           = 68225 // 拉取远端信息失败
	VMIPNotAssigned        = 68228 // 该 IP 没有分配给这台实例
	VMNoteTooLong          = 68229 // 备注 / 说明太长（客户备注、快照说明、备份备注最多 100 个字）
	VMSnapshotNotFound     = 68230 // 快照不存在或不属于该实例
	VMFirewallRuleNotFound = 68231 // 防火墙规则不存在或不属于该实例
	VMPanelTransferring    = 68232 // 有实例过户还在同步到上游，暂时不能打开上游面板
	VMPasswordInvalid      = 68233 // 指定的新密码不合规（长度、字符、大小写）
)

// SSL 证书自助动作错误码
const (
	SSLOpFailed     = 68220 // 证书渠道请求失败
	SSLVerifyFailed = 68221 // 域名验证未通过
	SSLNotIssued    = 68222 // 证书尚未签发
)
