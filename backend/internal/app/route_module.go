package app

// 线路（后台改造第三步一期）：线路增删改查与四个开关、商品可售范围、选购页「地域 → 可用区 → 线路」，
// 以及两个迁移小工具（只在商业版，route_tools_pro.go）。社区版也有，不剔除。
//
// 线路属于「交付」：跟交付模块同一个开关 APP_MODULE_DELIVERY_ENABLED（默认开）。开关只管这些接口注册不注册；
// 下单 / 续费 / 升级 / 出账里的线路判定（biz/service/route_policy）按库里的数据走，不看开关——
// 关掉交付模块不能让已经勾了线路的商品绕过线路的开关和可见范围。
//
// 每个接口归哪个版本统一由 edition.RouteHas 决定（pkg/edition/route.go），权限点种子
// （tools/seed/seedmenu/zz_route.go）用同一张表，两边对得上。

import (
	routehandler "Printf/backend_template/biz/handler/route"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/postgres/migrate"

	hertzapp "github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
)

// RouteMigrationEntities 线路的表（只建新表，不给已有表加列，原因见 entity/route.entity.go 文件头）。
func RouteMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.Route{},
		&entity.ProductRoute{},
		&entity.ServiceInstanceRoute{},
	}
}

// orderRouteOptionsAuthority 代客下单取线路的接口权限点。登记了替代点：有代客下单（admin:orders:post）或
// 「可售范围-查看」任意一个就放行——它只读、只列这个商品可售的线路，给代客下单弹窗用，
// 不该要求只有下单权限的角色再去勾可售范围的查看权限（前端提出）。
const orderRouteOptionsAuthority = "admin:orders:route-options:get"

func init() {
	middleware.RegisterAuthorityAnyOf(orderRouteOptionsAuthority, "admin:orders:post", "admin:products::routes:get")
	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("business.routes", deliveryEnabled, registerRoutes),
		entities: RouteMigrationEntities(),
		enabled:  deliveryEnabled,
	})
}

// routeAdder 只注册本构建里有的功能（版本归属见 edition.RouteHas）。
type routeAdder func(method, path, capability string, h hertzapp.HandlerFunc)

func registerRoutes(r *server.Hertz) {
	admin := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	add := routeAdder(func(method, path, capability string, h hertzapp.HandlerFunc) {
		if !edition.RouteHas(capability) {
			return
		}
		admin.Handle(method, path, h)
	})

	// ---- 线路 ----
	add("GET", "/routes", edition.RouteManage, routehandler.ListRoutes)
	add("POST", "/routes", edition.RouteManage, routehandler.CreateRoute)
	add("GET", "/routes/:id", edition.RouteManage, routehandler.GetRoute)
	add("PUT", "/routes/:id", edition.RouteManage, routehandler.UpdateRoute)
	add("DELETE", "/routes/:id", edition.RouteManage, routehandler.DeleteRoute)
	add("PUT", "/routes/:id/switches", edition.RouteSwitches, routehandler.SetRouteSwitches)

	// ---- 商品可售范围 ----
	add("GET", "/products/:id/routes", edition.RouteProductScope, routehandler.GetProductRoutes)
	add("PUT", "/products/:id/routes", edition.RouteProductScope, routehandler.SaveProductRoutes)

	// ---- 代客下单取线路（只读；有代客下单权限就能调，见 orderRouteOptionsAuthority）----
	add("GET", "/orders/route-options", edition.RouteProductScope, routehandler.OrderRouteOptions)

	// ---- 迁移小工具（商业版）----
	registerRouteTools(add)

	// ---- 选购页：地域 → 可用区 → 线路（访客可调；带了用户令牌按客户身份过滤可见范围）----
	if edition.RouteHas(edition.RouteStorefront) {
		r.GET("/api/v1/products/:id/placements", middleware.JWTAuthOptional(), middleware.TenantResolver(), routehandler.ProductPlacements)
	}
}
