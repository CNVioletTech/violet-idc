package seedmenu

import "Printf/backend_template/pkg/edition"

// route 线路（后台改造第三步一期）的接口权限点（internal/app/route_module.go）。
//
// 文件名带 zz_ 前缀：init 按文件名顺序执行，排在最后追加，老库已有权限点的 sort_number 不变。
// 每条带上归属的功能，与路由注册用同一张版本归属表（edition.RouteHas），某项功能改成只给商业版时两边一起变。
//
// 「开关」单独授权：能拨开关 ≠ 能改线路的可用区、上游参数。迁移小工具的预览与写入也分开授权：能看 ≠ 能写。
var routePerms = []struct {
	Menu
	capability string
}{
	{Menu{Title: "线路-列表", Path: "/api/v1/admin/routes", Authority: "admin:routes:get"}, edition.RouteManage},
	{Menu{Title: "线路-新建", Path: "/api/v1/admin/routes", Authority: "admin:routes:post"}, edition.RouteManage},
	{Menu{Title: "线路-详情", Path: "/api/v1/admin/routes/:id", Authority: "admin:routes::get"}, edition.RouteManage},
	{Menu{Title: "线路-修改", Path: "/api/v1/admin/routes/:id", Authority: "admin:routes::put"}, edition.RouteManage},
	{Menu{Title: "线路-删除", Path: "/api/v1/admin/routes/:id", Authority: "admin:routes::delete"}, edition.RouteManage},
	{Menu{Title: "线路-开关", Path: "/api/v1/admin/routes/:id/switches", Authority: "admin:routes::switches:put"}, edition.RouteSwitches},
	{Menu{Title: "商品-可售范围查看", Path: "/api/v1/admin/products/:id/routes", Authority: "admin:products::routes:get"}, edition.RouteProductScope},
	{Menu{Title: "商品-可售范围保存", Path: "/api/v1/admin/products/:id/routes", Authority: "admin:products::routes:put"}, edition.RouteProductScope},
	// 代客下单取线路：有「订单-代客下单」或「商品-可售范围查看」任意一个也放行（替代点，见 internal/app/route_module.go）
	{Menu{Title: "订单-代客下单取线路", Path: "/api/v1/admin/orders/route-options", Authority: "admin:orders:route-options:get"}, edition.RouteProductScope},
	{Menu{Title: "线路-从规格生成线路预览", Path: "/api/v1/admin/products/:id/routes/from-specs/preview", Authority: "admin:products::routes:from-specs:preview:post"}, edition.RouteMigrateTools},
	{Menu{Title: "线路-从规格生成线路", Path: "/api/v1/admin/products/:id/routes/from-specs", Authority: "admin:products::routes:from-specs:post"}, edition.RouteMigrateTools},
	{Menu{Title: "线路-实例归线路预览", Path: "/api/v1/admin/route-assignments/preview", Authority: "admin:route-assignments:preview:post"}, edition.RouteMigrateTools},
	{Menu{Title: "线路-实例归线路", Path: "/api/v1/admin/route-assignments", Authority: "admin:route-assignments:post"}, edition.RouteMigrateTools},
}

func init() {
	for _, d := range routePerms {
		if edition.RouteHas(d.capability) {
			optionalMenus = append(optionalMenus, d.Menu)
		}
	}
}
