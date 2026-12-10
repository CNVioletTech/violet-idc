package edition

// 交付模块（接入点 / 地域与可用区 / 镜像 / 开通任务）各项功能的版本归属——**只在这一张表里改**。
//
// 值为空串 = 两个版本都有；填一个功能键（如 FeatureRealName）= 只有编进了该功能的构建才有。
// 路由注册（internal/app/delivery_module.go）、权限点种子（tools/seed/seedmenu/zz_delivery.go）、
// 定时探测任务、下单实名检查都只问 DeliveryHas，不各自判断版本。
//
// 例：要把「定时探测」和「影响面」改成只给商业版，新增一个商业版功能键（比如 FeatureDeliveryOps，
// 登记进 commercialOnly），再把下面两行的值改成它即可；前端按 /api/v1/site/version 的 features 隐藏。
const (
	DeliveryEndpointTest   = "delivery.endpoint_test"   // 接入点测试连接（单个 / 全部 / 未保存的配置）
	DeliveryEndpointProbe  = "delivery.endpoint_probe"  // 接入点定时探测与通讯状态
	DeliveryEndpointImpact = "delivery.endpoint_impact" // 接入点影响面
	DeliveryZones          = "delivery.zones"           // 地域与可用区管理、上游位置候选、选购页可用区要求
	DeliveryImages         = "delivery.images"          // 镜像按接入点导入、镜像与系统类别管理
	DeliveryTasks          = "delivery.tasks"           // 开通任务列表、手动重试、备注与关闭
	DeliveryRealNameGate   = "delivery.realname_gate"   // 下单时按可用区拦截未实名客户
)

var deliveryFeature = map[string]string{
	DeliveryEndpointTest:   "",
	DeliveryEndpointProbe:  "",
	DeliveryEndpointImpact: "",
	DeliveryZones:          "",
	DeliveryImages:         "",
	DeliveryTasks:          "",
	// 实名认证本身是商业版功能（社区版提交实名回 72800），社区版客户无从完成实名，拦了就买不了
	DeliveryRealNameGate: FeatureRealName,
}

// DeliveryHas 交付模块的某项功能在本构建里有没有。未登记的键一律 false（写错键名不会悄悄放行）。
func DeliveryHas(capability string) bool {
	f, ok := deliveryFeature[capability]
	if !ok {
		return false
	}
	return f == "" || Has(f)
}

// DeliveryCapabilities 全部交付功能 → 本构建有没有（报告与前端对接说明用）。
func DeliveryCapabilities() map[string]bool {
	out := make(map[string]bool, len(deliveryFeature))
	for k := range deliveryFeature {
		out[k] = DeliveryHas(k)
	}
	return out
}
