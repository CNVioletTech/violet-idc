package edition

// 线路（后台改造第三步一期：线路、四个开关、商品可售范围、选购页三级选择、保留天数覆盖、
// 可见范围、两个迁移小工具）各项功能的版本归属——**只在这一张表里改**。
//
// 值为空串 = 两个版本都有；填一个功能键 = 只有编进了该功能的构建才有。
// 路由注册（internal/app/route_module.go）、权限点种子（tools/seed/seedmenu/zz_route.go）、
// 下单 / 续费 / 升级时的可见范围判断（biz/service/route_policy）都只问 RouteHas，不各自判断版本。
//
// 原则：结构进社区版，运营增值进商业版。会员、代理商本身是商业版功能，所以可见范围里的
// 「仅会员」「仅代理商」跟着它们走；两个迁移小工具服务于魔方 V10 转售商品，跟着 upstream 走。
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

var routeFeature = map[string]string{
	RouteManage:           "",
	RouteSwitches:         "",
	RouteProductScope:     "",
	RouteStorefront:       "",
	RouteRetainDays:       "",
	RouteVisibilityMember: FeatureMembership,
	RouteVisibilityAgent:  FeatureReseller,
	RouteMigrateTools:     FeatureUpstream,
}

// RouteHas 线路的某项功能在本构建里有没有。未登记的键一律 false（写错键名不会悄悄放行）。
func RouteHas(capability string) bool {
	f, ok := routeFeature[capability]
	if !ok {
		return false
	}
	return f == "" || Has(f)
}

// RouteCapabilities 全部线路功能 → 本构建有没有（管理端线路列表回给前端、报告与对接说明用）。
func RouteCapabilities() map[string]bool {
	out := make(map[string]bool, len(routeFeature))
	for k := range routeFeature {
		out[k] = RouteHas(k)
	}
	return out
}
