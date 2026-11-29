package tenant

import (
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/service/tenant_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListTenant .
// @Summary AdminListTenant
// @Description // AdminListTenant .
// @router /api/v1/admin/tenants [GET]
// @Tags tenant
// @Produce json
// @Param req query tenant.AdminListTenantReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=tenant.AdminListTenantResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListTenant(ctx context.Context, c *app.RequestContext) {
	var req tenant.AdminListTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().AdminListTenant(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminGetTenant .
// @Summary AdminGetTenant
// @Description // AdminGetTenant .
// @router /api/v1/admin/tenants/:id [GET]
// @Tags tenant
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query tenant.AdminGetTenantReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=tenant.TenantInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGetTenant(ctx context.Context, c *app.RequestContext) {
	var req tenant.AdminGetTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().AdminGetTenant(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminUpdateTenant .
// @Summary AdminUpdateTenant
// @Description // AdminUpdateTenant .
// @router /api/v1/admin/tenants/:id [PUT]
// @Tags tenant
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body tenant.AdminUpdateTenantReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=tenant.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUpdateTenant(ctx context.Context, c *app.RequestContext) {
	var req tenant.AdminUpdateTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().AdminUpdateTenant(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminFreezeTenant .
// @Summary AdminFreezeTenant
// @Description // AdminFreezeTenant .
// @router /api/v1/admin/tenants/:id/freeze [POST]
// @Tags tenant
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body tenant.AdminFreezeTenantReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=tenant.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminFreezeTenant(ctx context.Context, c *app.RequestContext) {
	var req tenant.AdminFreezeTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().AdminFreezeTenant(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminUnfreezeTenant .
// @Summary AdminUnfreezeTenant
// @Description // AdminUnfreezeTenant .
// @router /api/v1/admin/tenants/:id/unfreeze [POST]
// @Tags tenant
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body tenant.AdminUnfreezeTenantReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=tenant.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUnfreezeTenant(ctx context.Context, c *app.RequestContext) {
	var req tenant.AdminUnfreezeTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().AdminUnfreezeTenant(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetMyTenant .
// @Summary GetMyTenant
// @Description // GetMyTenant .
// @router /api/v1/tenant [GET]
// @Tags tenant
// @Produce json
// @Param req query tenant.GetMyTenantReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=tenant.TenantInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetMyTenant(ctx context.Context, c *app.RequestContext) {
	var req tenant.GetMyTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().GetMyTenant(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateMyTenant .
// @Summary UpdateMyTenant
// @Description // UpdateMyTenant .
// @router /api/v1/tenant [PUT]
// @Tags tenant
// @Accept json
// @Produce json
// @Param req body tenant.UpdateMyTenantReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=tenant.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateMyTenant(ctx context.Context, c *app.RequestContext) {
	var req tenant.UpdateMyTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().UpdateMyTenant(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// SubmitRealName .
// @Summary SubmitRealName
// @Description // SubmitRealName .
// @router /api/v1/tenant/real-name [POST]
// @Tags tenant
// @Accept json
// @Produce json
// @Param req body tenant.SubmitRealNameReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=tenant.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func SubmitRealName(ctx context.Context, c *app.RequestContext) {
	var req tenant.SubmitRealNameReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := tenant_service.Get().SubmitRealName(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetTenantDashboard .
// @router /api/v1/tenants/dashboard [GET]
func GetTenantDashboard(ctx context.Context, c *app.RequestContext) {
	var req tenant.GetTenantDashboardReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := tenant_service.Get().GetTenantDashboard(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetTenantBillingSummary .
// @router /api/v1/tenants/billing-summary [GET]
func GetTenantBillingSummary(ctx context.Context, c *app.RequestContext) {
	var req tenant.GetTenantBillingSummaryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := tenant_service.Get().GetTenantBillingSummary(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
