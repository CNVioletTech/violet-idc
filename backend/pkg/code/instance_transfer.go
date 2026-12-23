package code

// InstanceTransfer 客户自助实例过户（商业版）错误码 72640-72689
const (
	TransferFeatureDisabled        = 72641 // 实例过户功能未开放
	TransferNotFound               = 72642 // 过户记录不存在
	TransferInstanceNotFound       = 72643 // 实例不存在
	TransferStateInvalid           = 72644 // 这条过户已处理
	TransferExpired                = 72645 // 过户已超时失效
	TransferTargetNotFound         = 72646 // 未找到可接收过户的账号
	TransferToSelf                 = 72647 // 不能过户给自己
	TransferPendingExists          = 72648 // 已有待处理的过户
	TransferTargetRequired         = 72649 // 请填写对方账号/手机/邮箱
	TransferFailed                 = 72650 // 过户失败
	TransferInstanceNotActive      = 72651 // 实例未开通
	TransferInstanceSuspended      = 72652 // 实例已暂停/冻结
	TransferInstanceExpired        = 72653 // 实例已过期
	TransferInstanceTerminated     = 72654 // 实例已退订
	TransferOverdue                = 72655 // 有欠费
	TransferTenantFrozen           = 72656 // 账号已冻结
	TransferUnpaidOrder            = 72657 // 有未完成订单
	TransferInvoiceUnsettled       = 72658 // 未结账单无法自动作废（合并/部分支付）
	TransferChanging               = 72659 // 正在变配中
	TransferTaskRunning            = 72660 // 有进行中的开通/续费任务
	TransferPendingDowngrade       = 72661 // 有待生效的降配
	TransferSupplyBound            = 72662 // 经开放接口/魔方对接进货，绑定了下游系统
	TransferResellerOwned          = 72663 // 代理商名下实例按代理价计费
	TransferBillingTypeUnsupported = 72664 // 只支持包年包月实例
	TransferRemarkTooLong          = 72666 // 留言太长
	TransferForbidden              = 72667 // 无权执行这个操作
	TransferSettingsInvalid        = 72668 // 设置取值不合法
	TransferIdentityMissing        = 72669 // 用户身份缺失
	TransferRefundPending          = 72670 // 有还没处理的退款申请
)
