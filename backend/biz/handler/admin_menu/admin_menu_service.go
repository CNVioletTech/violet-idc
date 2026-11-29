package admin_menu

import (
	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/biz/service/admin_menu_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListMenu .
// @Summary ListMenu
// @Description // ListMenu .
// @router /api/v1/admin/menus [GET]
// @Tags admin_menu
// @Produce json
// @Param req query admin_menu.ListMenuReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu.ListMenuResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListMenu(ctx context.Context, c *app.RequestContext) {
	var req admin_menu.ListMenuReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_service.Get().ListMenu(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetMenu .
// @Summary GetMenu
// @Description // GetMenu .
// @router /api/v1/admin/menus/:menuId [GET]
// @Tags admin_menu
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_menu.GetMenuReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu.MenuInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetMenu(ctx context.Context, c *app.RequestContext) {
	var req admin_menu.GetMenuReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_service.Get().GetMenu(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateMenu .
// @Summary CreateMenu
// @Description // CreateMenu .
// @router /api/v1/admin/menus [POST]
// @Tags admin_menu
// @Accept json
// @Produce json
// @Param req body admin_menu.CreateMenuReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateMenu(ctx context.Context, c *app.RequestContext) {
	var req admin_menu.CreateMenuReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_service.Get().CreateMenu(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateMenu .
// @Summary UpdateMenu
// @Description // UpdateMenu .
// @router /api/v1/admin/menus/:menuId [PUT]
// @Tags admin_menu
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_menu.UpdateMenuReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateMenu(ctx context.Context, c *app.RequestContext) {
	var req admin_menu.UpdateMenuReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_service.Get().UpdateMenu(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteMenu .
// @Summary DeleteMenu
// @Description // DeleteMenu .
// @router /api/v1/admin/menus/:menuId [DELETE]
// @Tags admin_menu
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_menu.DeleteMenuReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_menu.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteMenu(ctx context.Context, c *app.RequestContext) {
	var req admin_menu.DeleteMenuReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_service.Get().DeleteMenu(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
