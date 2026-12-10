package plugin

// SuspendForwarder 是 provisioner 的可选能力：说明本渠道的暂停 / 解除暂停是否真的会发到上游。
//
// 没实现它的渠道一律视为「会发」。实现它的是那些按配置或按产品性质根本不转发的渠道：
// 转售渠道（zjmf / mofang_finance）没开「暂停透传」时 Suspend / Unsuspend 直接返回 nil；
// SSL 证书签发后没法停。
//
// 用途：渠道用不了（插件停用、接入点停用）时，平台据此判断这次暂停「本来就不用做」，
// 而不是记成一条失败任务、转待人工。判断只读配置（插件实例由接入点上存的配置构造），
// 不连上游，所以实现里不能发请求。
type SuspendForwarder interface {
	ForwardsSuspend() bool
}
