package edition

// 交付模块（接入点 / 地域与可用区 / 镜像 / 开通任务）的功能键登记表。
//
// 2.6.3.0 起只有一个版本，登记在这里的功能全部都有，不再有「跟着某个商业版功能走」的说法。
// 表留着是因为路由注册（internal/app/delivery_module.go）、权限点种子（tools/seed/seedmenu/zz_delivery.go）
// 共用这一份键名：写错键名时 DeliveryHas 回 false，接口不会被悄悄注册上。
const (
	DeliveryEndpointTest   = "delivery.endpoint_test"   // 接入点测试连接（单个 / 全部 / 未保存的配置）
	DeliveryEndpointProbe  = "delivery.endpoint_probe"  // 接入点定时探测与通讯状态
	DeliveryEndpointImpact = "delivery.endpoint_impact" // 接入点影响面
	DeliveryZones          = "delivery.zones"           // 地域与可用区管理、上游位置候选、选购页可用区要求
	DeliveryImages         = "delivery.images"          // 镜像按接入点导入、镜像与系统类别管理
	DeliveryTasks          = "delivery.tasks"           // 开通任务列表、手动重试、备注与关闭
	DeliveryRealNameGate   = "delivery.realname_gate"   // 下单时按可用区拦截未实名客户
)

var deliveryCaps = map[string]bool{
	DeliveryEndpointTest:   true,
	DeliveryEndpointProbe:  true,
	DeliveryEndpointImpact: true,
	DeliveryZones:          true,
	DeliveryImages:         true,
	DeliveryTasks:          true,
	DeliveryRealNameGate:   true,
}

// DeliveryHas 这项功能有没有登记。登记了的全部都有；没登记的键一律 false（写错键名不会悄悄放行）。
func DeliveryHas(capability string) bool { return deliveryCaps[capability] }

// DeliveryCapabilities 全部功能键 → true（回给前端、报告与对接说明用）。
func DeliveryCapabilities() map[string]bool {
	out := make(map[string]bool, len(deliveryCaps))
	for k := range deliveryCaps {
		out[k] = true
	}
	return out
}
