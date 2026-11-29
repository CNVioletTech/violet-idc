package admin_organization

import (
	"Printf/backend_template/biz/model/hertz/admin_organization"
	"Printf/backend_template/biz/service/admin_organization_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListOrganization .
// @Summary ListOrganization
// @Description // ListOrganization .
// @router /api/v1/admin/organizations [GET]
// @Tags admin_organization
// @Produce json
// @Param req query admin_organization.ListOrganizationReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_organization.ListOrganizationResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListOrganization(ctx context.Context, c *app.RequestContext) {
	var req admin_organization.ListOrganizationReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_organization_service.Get().ListOrganization(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetOrganization .
// @Summary GetOrganization
// @Description // GetOrganization .
// @router /api/v1/admin/organizations/:organizationId [GET]
// @Tags admin_organization
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_organization.GetOrganizationReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_organization.OrganizationInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetOrganization(ctx context.Context, c *app.RequestContext) {
	var req admin_organization.GetOrganizationReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_organization_service.Get().GetOrganization(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateOrganization .
// @Summary CreateOrganization
// @Description // CreateOrganization .
// @router /api/v1/admin/organizations [POST]
// @Tags admin_organization
// @Accept json
// @Produce json
// @Param req body admin_organization.CreateOrganizationReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_organization.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateOrganization(ctx context.Context, c *app.RequestContext) {
	var req admin_organization.CreateOrganizationReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_organization_service.Get().CreateOrganization(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateOrganization .
// @Summary UpdateOrganization
// @Description // UpdateOrganization .
// @router /api/v1/admin/organizations/:organizationId [PUT]
// @Tags admin_organization
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_organization.UpdateOrganizationReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_organization.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateOrganization(ctx context.Context, c *app.RequestContext) {
	var req admin_organization.UpdateOrganizationReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_organization_service.Get().UpdateOrganization(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteOrganization .
// @Summary DeleteOrganization
// @Description // DeleteOrganization .
// @router /api/v1/admin/organizations/:organizationId [DELETE]
// @Tags admin_organization
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_organization.DeleteOrganizationReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_organization.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteOrganization(ctx context.Context, c *app.RequestContext) {
	var req admin_organization.DeleteOrganizationReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_organization_service.Get().DeleteOrganization(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
