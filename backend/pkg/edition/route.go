package edition

// 线路（线路、四个开关、商品可售范围、选购页三级选择、保留天数覆盖、可见范围、两个迁移小工具）
// 的功能键登记表。写法与交付模块的表（delivery.go）一样，登记了的全部都有。
// 路由注册（internal/app/route_module.go）、权限点种子（tools/seed/seedmenu/zz_route.go）、
// 下单 / 续费 / 升级时的可见范围判断（biz/service/route_policy）共用这一份键名。
const (
	RouteManage           = "route.manage"            // 线路增删改查（含四个开关、状态、排序、适用业务线、上游参数）
	RouteSwitches         = "route.switches"          // 前台显示 / 新购 / 升级 / 续费 四个开关的快捷修改与生效
	RouteProductScope     = "route.product_scope"     // 商品可售范围（勾选线路）与下单、购物车带线路
	RouteStorefront       = "route.storefront"        // 选购页「地域 → 可用区 → 线路」接口
	RouteRetainDays       = "route.retain_days"       // 线路上的到期保留天数覆盖全站
	RouteVisibilityMember = "route.visibility_member" // 可见范围「仅会员」（本站直接注册的客户）
	RouteVisibilityAgent  = "route.visibility_agent"  // 可见范围「仅代理商」
	RouteMigrateTools     = "route.migrate_tools"     // 从规格生成线路、把已有实例归到线路（先预览、确认后写入）
)

var routeCaps = map[string]bool{
	RouteManage:           true,
	RouteSwitches:         true,
	RouteProductScope:     true,
	RouteStorefront:       true,
	RouteRetainDays:       true,
	RouteVisibilityMember: true,
	RouteVisibilityAgent:  true,
	RouteMigrateTools:     true,
}

// RouteHas 这项功能有没有登记。登记了的全部都有；没登记的键一律 false（写错键名不会悄悄放行）。
func RouteHas(capability string) bool { return routeCaps[capability] }

// RouteCapabilities 全部功能键 → true（回给前端、报告与对接说明用）。
func RouteCapabilities() map[string]bool {
	out := make(map[string]bool, len(routeCaps))
	for k := range routeCaps {
		out[k] = true
	}
	return out
}
