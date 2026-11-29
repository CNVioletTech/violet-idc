package code

// Resource 资源管理错误码 60400-60499
const (
	ResourceSuccess        = 60400 // 资源操作成功
	ResourceCreateFailed   = 60401 // 资源创建失败
	ResourceUpdateFailed   = 60402 // 资源更新失败
	ResourceDeleteFailed   = 60403 // 资源删除失败
	ResourceNotFound       = 60404 // 资源不存在
	ResourceInvalidStatus  = 60405 // 资源状态异常
	ResourceAlreadyExists  = 60406 // 资源已存在
	ResourceInvalidRequest = 60407 // 资源请求参数错误

	// 资源域 60410-60429
	ResourceDomainNotFound        = 60410 // 资源域不存在
	ResourceDomainCreateFailed    = 60411 // 资源域创建失败
	ResourceDomainUpdateFailed    = 60412 // 资源域更新失败
	ResourceDomainDeleteFailed    = 60413 // 资源域删除失败
	ResourceDomainCodeExists      = 60414 // 资源域编码已存在
	ResourceDomainHasChildren     = 60415 // 资源域包含子级，无法删除
	ResourceDomainHasPools        = 60416 // 资源域包含资源池，无法删除
	ResourceDomainInvalidProvider = 60417 // 不支持的资源供应商类型

	// 资源池 60430-60449
	ResourcePoolNotFound         = 60430 // 资源池不存在
	ResourcePoolCreateFailed     = 60431 // 资源池创建失败
	ResourcePoolUpdateFailed     = 60432 // 资源池更新失败
	ResourcePoolDeleteFailed     = 60433 // 资源池删除失败
	ResourcePoolCapacityExceeded = 60434 // 资源池容量已用完
	ResourcePoolHasInstances     = 60435 // 资源池包含资源实例，无法删除
	ResourcePoolInvalidCapacity  = 60436 // 资源池容量参数无效
	ResourcePoolDomainNotFound   = 60437 // 资源池所属资源域不存在

	// 资源实例 60450-60479
	ResourceInstanceNotFound         = 60450 // 资源实例不存在
	ResourceInstanceCreateFailed     = 60451 // 资源实例创建失败
	ResourceInstanceUpdateFailed     = 60452 // 资源实例更新失败
	ResourceInstanceDeleteFailed     = 60453 // 资源实例删除失败
	ResourceInstanceAlreadyAllocated = 60454 // 资源实例已分配
	ResourceAllocationFailed         = 60455 // 资源分配失败
	ResourceCapacityExceeded         = 60456 // 资源容量超出限制
	ResourceInstanceIdentifierExists = 60457 // 资源标识符已存在
	ResourceInstancePoolNotFound     = 60458 // 资源实例所属资源池不存在
	ResourceInstanceInvalidStatus    = 60459 // 资源实例状态非法
)
