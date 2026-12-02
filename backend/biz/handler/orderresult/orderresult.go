// Package orderresult 开通结果页的 HTTP 薄层（路由见 internal/app/console_modules.go）。
package orderresult

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// Instances GET /api/v1/orders/:id/instances —— 这张订单开出来的实例（只查本租户的订单）
//
//	{"list":[{"id":147,"instance_no":"…","status":0,"product_line":"vm","specs":{…},"main_ip":"",…}]}
func Instances(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(ctx, c, code.OrderNotFound)
		return
	}
	list, ret := service_instance_service.OrderInstances(ctx, middleware.TenantIDFromRequest(c), id)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}
