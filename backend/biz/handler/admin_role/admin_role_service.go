package admin_role

import (
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/service/admin_role_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListRole .
// @Summary ListRole
// @Description // ListRole .
// @router /api/v1/admin/role/list [GET]
// @Tags admin_role
// @Produce json
// @Param req query admin_role.ListRoleReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_role.ListRoleResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListRole(ctx context.Context, c *app.RequestContext) {
	var req admin_role.ListRoleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_role_service.Get().ListRole(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetRole .
// @Summary GetRole
// @Description // GetRole .
// @router /api/v1/admin/role/:roleId [GET]
// @Tags admin_role
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_role.GetRoleReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_role.RoleInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetRole(ctx context.Context, c *app.RequestContext) {
	var req admin_role.GetRoleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_role_service.Get().GetRole(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateRole .
// @Summary CreateRole
// @Description // CreateRole .
// @router /api/v1/admin/role [POST]
// @Tags admin_role
// @Accept json
// @Produce json
// @Param req body admin_role.CreateRoleReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_role.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateRole(ctx context.Context, c *app.RequestContext) {
	var req admin_role.CreateRoleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_role_service.Get().CreateRole(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateRole .
// @Summary UpdateRole
// @Description // UpdateRole .
// @router /api/v1/admin/role/:roleId [PUT]
// @Tags admin_role
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_role.UpdateRoleReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_role.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateRole(ctx context.Context, c *app.RequestContext) {
	var req admin_role.UpdateRoleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_role_service.Get().UpdateRole(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteRole .
// @Summary DeleteRole
// @Description // DeleteRole .
// @router /api/v1/admin/role/:roleId [DELETE]
// @Tags admin_role
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_role.DeleteRoleReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_role.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteRole(ctx context.Context, c *app.RequestContext) {
	var req admin_role.DeleteRoleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_role_service.Get().DeleteRole(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetRoleMenus .
// @Summary GetRoleMenus
// @Description // GetRoleMenus .
// @router /api/v1/admin/role/:roleId/menus [GET]
// @Tags admin_role
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_role.GetRoleMenusReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_role.GetRoleMenusResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetRoleMenus(ctx context.Context, c *app.RequestContext) {
	var req admin_role.GetRoleMenusReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_role_service.Get().GetRoleMenus(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateRoleMenus .
// @Summary UpdateRoleMenus
// @Description // UpdateRoleMenus .
// @router /api/v1/admin/role/:roleId/menus [PUT]
// @Tags admin_role
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_role.UpdateRoleMenusReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_role.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateRoleMenus(ctx context.Context, c *app.RequestContext) {
	var req admin_role.UpdateRoleMenusReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_role_service.Get().UpdateRoleMenus(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
