package resource

import (
	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/biz/service/resource_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListResourceDomain .
// @Summary ListResourceDomain
// @Description // ListResourceDomain .
// @router /api/v1/admin/resource-domains [GET]
// @Tags resource
// @Produce json
// @Param req query resource.ListResourceDomainReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=resource.ListResourceDomainResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListResourceDomain(ctx context.Context, c *app.RequestContext) {
	var req resource.ListResourceDomainReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().ListResourceDomain(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateResourceDomain .
// @Summary CreateResourceDomain
// @Description // CreateResourceDomain .
// @router /api/v1/admin/resource-domains [POST]
// @Tags resource
// @Accept json
// @Produce json
// @Param req body resource.CreateResourceDomainReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateResourceDomain(ctx context.Context, c *app.RequestContext) {
	var req resource.CreateResourceDomainReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().CreateResourceDomain(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateResourceDomain .
// @Summary UpdateResourceDomain
// @Description // UpdateResourceDomain .
// @router /api/v1/admin/resource-domains/:id [PUT]
// @Tags resource
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body resource.UpdateResourceDomainReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateResourceDomain(ctx context.Context, c *app.RequestContext) {
	var req resource.UpdateResourceDomainReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().UpdateResourceDomain(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteResourceDomain .
// @Summary DeleteResourceDomain
// @Description // DeleteResourceDomain .
// @router /api/v1/admin/resource-domains/:id [DELETE]
// @Tags resource
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body resource.DeleteResourceDomainReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteResourceDomain(ctx context.Context, c *app.RequestContext) {
	var req resource.DeleteResourceDomainReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().DeleteResourceDomain(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListResourcePool .
// @Summary ListResourcePool
// @Description // ListResourcePool .
// @router /api/v1/admin/resource-pools [GET]
// @Tags resource
// @Produce json
// @Param req query resource.ListResourcePoolReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=resource.ListResourcePoolResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListResourcePool(ctx context.Context, c *app.RequestContext) {
	var req resource.ListResourcePoolReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().ListResourcePool(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateResourcePool .
// @Summary CreateResourcePool
// @Description // CreateResourcePool .
// @router /api/v1/admin/resource-pools [POST]
// @Tags resource
// @Accept json
// @Produce json
// @Param req body resource.CreateResourcePoolReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateResourcePool(ctx context.Context, c *app.RequestContext) {
	var req resource.CreateResourcePoolReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().CreateResourcePool(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateResourcePool .
// @Summary UpdateResourcePool
// @Description // UpdateResourcePool .
// @router /api/v1/admin/resource-pools/:id [PUT]
// @Tags resource
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body resource.UpdateResourcePoolReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateResourcePool(ctx context.Context, c *app.RequestContext) {
	var req resource.UpdateResourcePoolReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().UpdateResourcePool(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteResourcePool .
// @Summary DeleteResourcePool
// @Description // DeleteResourcePool .
// @router /api/v1/admin/resource-pools/:id [DELETE]
// @Tags resource
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body resource.DeleteResourcePoolReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteResourcePool(ctx context.Context, c *app.RequestContext) {
	var req resource.DeleteResourcePoolReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().DeleteResourcePool(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListResourceInstance .
// @Summary ListResourceInstance
// @Description // ListResourceInstance .
// @router /api/v1/admin/resource-pools/:poolId/instances [GET]
// @Tags resource
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query resource.ListResourceInstanceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=resource.ListResourceInstanceResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListResourceInstance(ctx context.Context, c *app.RequestContext) {
	var req resource.ListResourceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().ListResourceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateResourceInstance .
// @Summary CreateResourceInstance
// @Description // CreateResourceInstance .
// @router /api/v1/admin/resource-pools/:poolId/instances [POST]
// @Tags resource
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body resource.CreateResourceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateResourceInstance(ctx context.Context, c *app.RequestContext) {
	var req resource.CreateResourceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().CreateResourceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateResourceInstance .
// @Summary UpdateResourceInstance
// @Description // UpdateResourceInstance .
// @router /api/v1/admin/resource-instances/:id [PUT]
// @Tags resource
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body resource.UpdateResourceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateResourceInstance(ctx context.Context, c *app.RequestContext) {
	var req resource.UpdateResourceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().UpdateResourceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteResourceInstance .
// @Summary DeleteResourceInstance
// @Description // DeleteResourceInstance .
// @router /api/v1/admin/resource-instances/:id [DELETE]
// @Tags resource
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body resource.DeleteResourceInstanceReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=resource.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteResourceInstance(ctx context.Context, c *app.RequestContext) {
	var req resource.DeleteResourceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().DeleteResourceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListPublicResourceDomain .
// @Summary ListPublicResourceDomain
// @Description // ListPublicResourceDomain .
// @router /api/v1/resource-domains [GET]
// @Tags resource
// @Produce json
// @Param req query resource.ListPublicResourceDomainReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=resource.ListResourceDomainResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListPublicResourceDomain(ctx context.Context, c *app.RequestContext) {
	var req resource.ListPublicResourceDomainReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := resource_service.Get().ListPublicResourceDomain(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
