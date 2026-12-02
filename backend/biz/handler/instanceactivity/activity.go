// Package instanceactivity 跨实例操作记录的 HTTP 薄层（路由见 internal/app/console_modules.go）。
package instanceactivity

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/activity_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// List GET /api/v1/instance-activities?product_line=&service_instance_id=&group=&actor_type=&start=&end=&page=&limit=
func List(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	rt, _ := strconv.ParseInt(c.Query("resource_type_id"), 10, 64)
	si, _ := strconv.ParseInt(c.Query("service_instance_id"), 10, 64)
	list, total, ret := activity_service.List(ctx, activity_service.Query{
		TenantID: middleware.TenantIDFromRequest(c), ResourceTypeID: rt, ProductLine: c.Query("product_line"), InstanceID: si,
		Group: c.Query("group"), ActorType: c.Query("actor_type"), Start: c.Query("start"), End: c.Query("end"),
		Page: page, Limit: limit,
	})
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// Groups GET /api/v1/instance-activities/groups —— 操作类型筛选项
func Groups(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, map[string]any{"list": activity_service.Groups})
}
