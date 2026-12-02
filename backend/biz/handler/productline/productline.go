// Package productline 业务线的 HTTP 薄层（路由见 internal/app/console_modules.go）。
//
// 一个客户端接口出全部业务线：内置线（云服务器、物理服务器…）+ 管理员自建的线 + 固定线
// （域名、企业邮箱…，由业务包往 pkg/productline 登记可用性）。开通渠道（资源类型）只在管理端出现。
// 业务在 biz/service/productline_service。
package productline

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// List GET /api/v1/product-lines（访客可调；登录了带本客户的实例数）
//
//	{"list":[{"key":"vm","type":"builtin","kind":"vm","name":"云服务器","legacy_keys":["rt-1","rt-5"],...},
//	         {"key":"domain","type":"fixed","title":"域名","available":true,"detail":{...},...}]}
func List(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, map[string]any{"list": productline_service.List(ctx, middleware.TenantIDFromRequest(c))})
}

// AdminList GET /api/v1/admin/product-lines
func AdminList(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, map[string]any{"list": productline_service.AdminList(ctx)})
}

// AdminOptions GET /api/v1/admin/product-lines/options
func AdminOptions(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, productline_service.Options())
}

func bind(c *app.RequestContext, v any) bool {
	if len(c.Request.Body()) == 0 {
		return true
	}
	return sonic.Unmarshal(c.Request.Body(), v) == nil
}

// AdminCreate POST /api/v1/admin/product-lines
func AdminCreate(ctx context.Context, c *app.RequestContext) {
	var req productline_service.SaveReq
	if !bind(c, &req) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	l, ret := productline_service.Create(ctx, req)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, l)
}

// AdminUpdate PUT /api/v1/admin/product-lines/:key
func AdminUpdate(ctx context.Context, c *app.RequestContext) {
	var req productline_service.SaveReq
	if !bind(c, &req) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	l, ret := productline_service.Update(ctx, c.Param("key"), req)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, l)
}

// AdminDelete DELETE /api/v1/admin/product-lines/:key
func AdminDelete(ctx context.Context, c *app.RequestContext) {
	if ret := productline_service.Delete(ctx, c.Param("key")); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminAssignChannel PUT /api/v1/admin/product-lines/channels/:resource_type_id  {"line":"dedicated"}
// 改开通渠道归到哪条业务线（"" = 恢复自动），返回改完后的整份列表。
func AdminAssignChannel(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("resource_type_id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(ctx, c, code.ProductLineNotFound)
		return
	}
	var req struct {
		Line *string `json:"line"`
	}
	if !bind(c, &req) || req.Line == nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	list, ret := productline_service.AssignChannel(ctx, id, *req.Line)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}
