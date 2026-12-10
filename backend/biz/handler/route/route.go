// Package route 线路（后台改造第三步一期）的管理端接口与选购页接口。手写路由，见 internal/app/route_module.go。
//
// 薄层：取参数 → route_service → 统一响应。接口说明见 docs/route-frontend-api.md。
package route

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func idParam(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

func qInt64(c *app.RequestContext, k string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(c.Query(k)), 10, 64)
	return v
}

func qInt(c *app.RequestContext, k string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(c.Query(k)))
	return v
}

// bind 解析 JSON 请求体；空体当成 {}。
func bind(ctx context.Context, c *app.RequestContext, v any) bool {
	body := c.Request.Body()
	if len(strings.TrimSpace(string(body))) == 0 {
		return true
	}
	if err := sonic.Unmarshal(body, v); err != nil {
		utils.ErrorDetail(ctx, c, code.RouteInvalidRequest, "请求体不是合法的 JSON 或字段类型不对")
		return false
	}
	return true
}

func respond(ctx context.Context, c *app.RequestContext, f *route_service.Fail, data any) {
	if f != nil {
		if f.Detail != "" {
			utils.ErrorDetail(ctx, c, f.Code, f.Detail)
		} else {
			utils.Error(ctx, c, f.Code)
		}
		return
	}
	utils.Ok(ctx, c, code.Success, data)
}

// ==================== 线路 ====================

// ListRoutes GET /api/v1/admin/routes?zone_id=&region_id=&business_line=&status=&keyword=&page=&limit=
func ListRoutes(ctx context.Context, c *app.RequestContext) {
	list, total, f := route_service.List(ctx, route_service.ListFilter{
		ZoneID: qInt64(c, "zone_id"), RegionID: qInt64(c, "region_id"), BusinessLine: c.Query("business_line"),
		Status: int16(qInt(c, "status")), Keyword: c.Query("keyword"), Page: qInt(c, "page"), Limit: qInt(c, "limit"),
	})
	respond(ctx, c, f, map[string]any{"list": list, "count": total,
		"global": route_service.CurrentGlobals(ctx), "capabilities": route_service.CurrentCapabilities()})
}

// GetRoute GET /api/v1/admin/routes/:id
func GetRoute(ctx context.Context, c *app.RequestContext) {
	r, f := route_service.Get(ctx, idParam(c))
	respond(ctx, c, f, map[string]any{"route": r, "global": route_service.CurrentGlobals(ctx),
		"capabilities": route_service.CurrentCapabilities()})
}

// CreateRoute POST /api/v1/admin/routes
func CreateRoute(ctx context.Context, c *app.RequestContext) {
	var in route_service.Input
	if !bind(ctx, c, &in) {
		return
	}
	id, f := route_service.Create(ctx, in)
	respond(ctx, c, f, map[string]any{"id": id})
}

// UpdateRoute PUT /api/v1/admin/routes/:id
func UpdateRoute(ctx context.Context, c *app.RequestContext) {
	var in route_service.Input
	if !bind(ctx, c, &in) {
		return
	}
	// impact：这次修改的影响面（只是提示）。notices 非空时前端弹给管理员看
	impact, f := route_service.UpdateWithImpact(ctx, idParam(c), in)
	respond(ctx, c, f, map[string]any{"impact": impact})
}

// SetRouteSwitches PUT /api/v1/admin/routes/:id/switches
func SetRouteSwitches(ctx context.Context, c *app.RequestContext) {
	var in route_service.SwitchesInput
	if !bind(ctx, c, &in) {
		return
	}
	impact, f := route_service.SetSwitchesWithImpact(ctx, idParam(c), in)
	respond(ctx, c, f, map[string]any{"impact": impact})
}

// DeleteRoute DELETE /api/v1/admin/routes/:id
func DeleteRoute(ctx context.Context, c *app.RequestContext) {
	respond(ctx, c, route_service.Delete(ctx, idParam(c)), nil)
}

// ==================== 商品可售范围 ====================

// GetProductRoutes GET /api/v1/admin/products/:id/routes
func GetProductRoutes(ctx context.Context, c *app.RequestContext) {
	s, f := route_service.GetProductScope(ctx, idParam(c))
	respond(ctx, c, f, s)
}

// SaveProductRoutes PUT /api/v1/admin/products/:id/routes  {route_ids: [...]}
func SaveProductRoutes(ctx context.Context, c *app.RequestContext) {
	var in route_service.SaveScopeInput
	if !bind(ctx, c, &in) {
		return
	}
	s, f := route_service.SaveProductScope(ctx, idParam(c), in)
	respond(ctx, c, f, s)
}

// ==================== 选购页 ====================

// ProductPlacements GET /api/v1/products/:id/placements（访客可调；带了用户令牌按客户身份过滤可见范围）
func ProductPlacements(ctx context.Context, c *app.RequestContext) {
	tid := middleware.TenantIDFromRequest(c)
	var rn int16
	if tid > 0 && globals.DB != nil && globals.DB.Pool != nil {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT real_name_status FROM tenants WHERE id = $1`, tid).Scan(&rn)
	}
	p, f := route_service.ProductPlacements(ctx, idParam(c), route_policy.Viewer{TenantID: tid, LoggedIn: tid > 0}, rn)
	respond(ctx, c, f, p)
}

// OrderRouteOptions GET /api/v1/admin/orders/route-options?product_id=&tenant_id=
// 代客下单弹窗取线路（只读）：有代客下单权限（admin:orders:post）就能调，不需要「可售范围-查看」。
func OrderRouteOptions(ctx context.Context, c *app.RequestContext) {
	o, f := route_service.OrderRouteOptions(ctx, qInt64(c, "product_id"), qInt64(c, "tenant_id"))
	respond(ctx, c, f, o)
}
