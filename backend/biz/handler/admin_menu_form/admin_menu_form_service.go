package admin_menu_form

import (
	"Printf/backend_template/biz/model/hertz/admin_menu_form"
	"Printf/backend_template/biz/service/admin_menu_form_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListMenuForm .
// @Summary ListMenuForm
// @Description // ListMenuForm .
// @router /api/v1/admin/menu-forms [GET]
// @Tags admin_menu_form
// @Produce json
// @Param req query admin_menu_form.ListMenuFormReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu_form.ListMenuFormResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListMenuForm(ctx context.Context, c *app.RequestContext) {
	var req admin_menu_form.ListMenuFormReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_form_service.Get().ListMenuForm(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetMenuForm .
// @Summary GetMenuForm
// @Description // GetMenuForm .
// @router /api/v1/admin/menu-forms/:id [GET]
// @Tags admin_menu_form
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_menu_form.GetMenuFormReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu_form.MenuFormInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetMenuForm(ctx context.Context, c *app.RequestContext) {
	var req admin_menu_form.GetMenuFormReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_form_service.Get().GetMenuForm(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetMenuFormByMenuId .
// @Summary GetMenuFormByMenuId
// @Description // GetMenuFormByMenuId .
// @router /api/v1/admin/menu-forms/by-menu/:menu_id [GET]
// @Tags admin_menu_form
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_menu_form.GetMenuFormByMenuIdReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu_form.MenuFormInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetMenuFormByMenuId(ctx context.Context, c *app.RequestContext) {
	var req admin_menu_form.GetMenuFormByMenuIdReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_form_service.Get().GetMenuFormByMenuId(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateMenuForm .
// @Summary CreateMenuForm
// @Description // CreateMenuForm .
// @router /api/v1/admin/menu-forms [POST]
// @Tags admin_menu_form
// @Accept json
// @Produce json
// @Param req body admin_menu_form.CreateMenuFormReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu_form.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateMenuForm(ctx context.Context, c *app.RequestContext) {
	var req admin_menu_form.CreateMenuFormReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_form_service.Get().CreateMenuForm(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateMenuForm .
// @Summary UpdateMenuForm
// @Description // UpdateMenuForm .
// @router /api/v1/admin/menu-forms/:id [PUT]
// @Tags admin_menu_form
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_menu_form.UpdateMenuFormReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_menu_form.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateMenuForm(ctx context.Context, c *app.RequestContext) {
	var req admin_menu_form.UpdateMenuFormReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_form_service.Get().UpdateMenuForm(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteMenuForm .
// @Summary DeleteMenuForm
// @Description // DeleteMenuForm .
// @router /api/v1/admin/menu-forms/:id [DELETE]
// @Tags admin_menu_form
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_menu_form.DeleteMenuFormReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_menu_form.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteMenuForm(ctx context.Context, c *app.RequestContext) {
	var req admin_menu_form.DeleteMenuFormReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_menu_form_service.Get().DeleteMenuForm(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
