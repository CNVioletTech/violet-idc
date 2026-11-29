package code

// Asset 资产账户错误码 60600-60699
const (
	AssetSuccess         = 60600 // 操作成功
	AssetCreateFailed    = 60601 // 创建资产账户失败
	AssetUpdateFailed    = 60602 // 更新资产账户失败
	AssetDeleteFailed    = 60603 // 删除资产账户失败
	AssetAccountNotFound = 60604 // 资产账户不存在
	AssetAlreadyExists   = 60605 // 资产账户已存在
	AssetInvalidStatus   = 60606 // 账户状态异常

	// 余额/金额相关
	InsufficientBalance = 60610 // 账户余额不足
	InvalidAmount       = 60611 // 无效的金额
	AmountMustPositive  = 60612 // 金额必须为正数

	// 状态相关
	AccountFrozen  = 60620 // 账户已被冻结
	AccountClosed  = 60621 // 账户已关闭
	FreezeFailed   = 60622 // 冻结账户失败
	UnfreezeFailed = 60623 // 解冻账户失败

	// 交易相关
	TransactionFailed             = 60630 // 交易失败
	TransactionNotFound           = 60631 // 交易记录不存在
	RechargeFailed                = 60632 // 充值失败
	RechargeSuccess               = 60633 // 充值成功
	WithdrawFailed                = 60634 // 提现失败
	WithdrawSuccess               = 60635 // 提现成功
	WithdrawAccountTypeNotAllowed = 60639 // 该账户类型不支持提现(仅现金账户可提现)
	WithdrawNotFound              = 60640 // 提现单不存在
	WithdrawAlreadyProcessed      = 60641 // 提现单已处理(已放款/已驳回)
	WithdrawApproveFailed         = 60642 // 提现放款失败
	WithdrawRejectFailed          = 60643 // 提现驳回失败
	RechargeBelowMin              = 60644 // 充值金额低于最低限额
	DeductFailed                  = 60636 // 扣款失败
	AdjustFailed                  = 60637 // 调账失败
	AdjustSuccess                 = 60638 // 调账成功

	// 租户/操作人
	AssetTenantMissing   = 60650 // 缺少租户ID
	AssetOperatorMissing = 60651 // 缺少操作人ID
)
