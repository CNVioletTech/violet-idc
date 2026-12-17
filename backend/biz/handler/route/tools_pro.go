package route

// 两个迁移小工具的接口（只在商业版）。先 preview（只读），确认后带 preview 返回的 token 写入。

import (
	"context"

	"Printf/backend_template/biz/service/route_service"

	"github.com/cloudwego/hertz/pkg/app"
)

// PreviewRoutesFromSpecs POST /api/v1/admin/products/:id/routes/from-specs/preview
func PreviewRoutesFromSpecs(ctx context.Context, c *app.RequestContext) {
	var in route_service.FromSpecsInput
	if !bind(ctx, c, &in) {
		return
	}
	p, f := route_service.PreviewFromSpecs(ctx, idParam(c), in)
	respond(ctx, c, f, p)
}

// ApplyRoutesFromSpecs POST /api/v1/admin/products/:id/routes/from-specs
func ApplyRoutesFromSpecs(ctx context.Context, c *app.RequestContext) {
	var in route_service.FromSpecsInput
	if !bind(ctx, c, &in) {
		return
	}
	r, f := route_service.ApplyFromSpecs(ctx, idParam(c), in)
	respond(ctx, c, f, r)
}

// PreviewRouteAssignments POST /api/v1/admin/route-assignments/preview
func PreviewRouteAssignments(ctx context.Context, c *app.RequestContext) {
	var in route_service.AssignInput
	if !bind(ctx, c, &in) {
		return
	}
	p, f := route_service.PreviewAssign(ctx, in)
	respond(ctx, c, f, p)
}

// ApplyRouteAssignments POST /api/v1/admin/route-assignments
func ApplyRouteAssignments(ctx context.Context, c *app.RequestContext) {
	var in route_service.AssignInput
	if !bind(ctx, c, &in) {
		return
	}
	r, f := route_service.ApplyAssign(ctx, in)
	respond(ctx, c, f, r)
}
