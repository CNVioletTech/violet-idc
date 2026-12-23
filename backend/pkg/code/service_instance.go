package code

// ServiceInstance 服务实例错误码 60500-60599
const (
	ServiceInstanceSuccess       = 60500 // 服务实例操作成功
	ServiceInstanceNotFound      = 60501 // 服务实例不存在
	ServiceInstanceCreateFailed  = 60502 // 服务实例创建失败
	ServiceInstanceUpdateFailed  = 60503 // 服务实例更新失败
	ServiceInstanceDeleteFailed  = 60504 // 服务实例删除失败
	ServiceInstanceAlreadyExists = 60505 // 服务实例已存在
	ServiceInstanceSuspended     = 60506 // 服务实例已暂停
	ServiceInstanceTerminated    = 60507 // 服务实例已终止
	ServiceInstanceExpired       = 60508 // 服务实例已过期
	InvalidServiceStatus         = 60509 // 服务实例状态非法
	ServiceInstanceForbidden     = 60510 // 无权操作此服务实例
	UpgradeNotAllowed            = 60511 // 当前状态不允许升级
	DowngradeNotAllowed          = 60512 // 当前状态不允许降级
	RenewFailed                  = 60513 // 续费失败
	RenewNotAllowed              = 60514 // 当前状态不允许续费
	SuspendFailed                = 60515 // 暂停服务实例失败
	UnsuspendFailed              = 60516 // 恢复服务实例失败
	TerminateFailed              = 60517 // 终止服务实例失败
	InvalidBillingCycle          = 60518 // 计费周期非法
	InvalidSpecs                 = 60519 // 规格配置非法
	UpgradeSpecsInvalid          = 60520 // 升级规格不合法
	DowngradeSpecsInvalid        = 60521 // 降级规格不合法
	ServiceInstanceListFailed    = 60522 // 服务实例查询失败
	ServiceInstanceAlreadyActive = 60523 // 服务实例已处于运行中
	ServiceInstanceNotSuspended  = 60524 // 服务实例未处于暂停状态
	VMSpecsNotConfigurable       = 60525 // 该商品未配置可变更的规格
	SpecComboNotAllowed          = 60526 // 所选配置组合不可用（违反商品的组合规则）
	AdminRenewInProgress         = 60527 // 这台机器上一次手工续费还没做完（防重复提交）
	AdminRenewExpiryChanged      = 60528 // 后台手工续费带的到期日和库里不一致（可能刚刚已经续过）
	UpgradeNeedsRenew            = 60529 // 机器已到期，要先续费再升配
	UpgradeNeedsSupport          = 60530 // 到期日还剩很多年的机器，客户不能自助升配，要联系客服
)
