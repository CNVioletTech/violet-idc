package app

import (
	routehandler "Printf/backend_template/biz/handler/route"
	"Printf/backend_template/pkg/edition"
)

// registerRouteTools 两个迁移小工具（从规格生成线路、把已有实例归到线路），只在商业版。
func registerRouteTools(add routeAdder) {
	add("POST", "/products/:id/routes/from-specs/preview", edition.RouteMigrateTools, routehandler.PreviewRoutesFromSpecs)
	add("POST", "/products/:id/routes/from-specs", edition.RouteMigrateTools, routehandler.ApplyRoutesFromSpecs)
	add("POST", "/route-assignments/preview", edition.RouteMigrateTools, routehandler.PreviewRouteAssignments)
	add("POST", "/route-assignments", edition.RouteMigrateTools, routehandler.ApplyRouteAssignments)
}
