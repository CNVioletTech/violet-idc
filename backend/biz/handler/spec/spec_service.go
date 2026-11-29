package spec

import (
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/service/spec_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListSpecTemplate .
// @Summary ListSpecTemplate
// @Description // ListSpecTemplate .
// @router /api/v1/admin/products/:productId/spec-templates [GET]
// @Tags spec
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query spec.ListSpecTemplateReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=spec.ListSpecTemplateResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListSpecTemplate(ctx context.Context, c *app.RequestContext) {
	var req spec.ListSpecTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := spec_service.Get().ListSpecTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateSpecTemplate .
// @Summary CreateSpecTemplate
// @Description // CreateSpecTemplate .
// @router /api/v1/admin/products/:productId/spec-templates [POST]
// @Tags spec
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body spec.CreateSpecTemplateReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=spec.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateSpecTemplate(ctx context.Context, c *app.RequestContext) {
	var req spec.CreateSpecTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := spec_service.Get().CreateSpecTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, utils.WithCreatedID(c, resp))
}

// UpdateSpecTemplate .
// @Summary UpdateSpecTemplate
// @Description // UpdateSpecTemplate .
// @router /api/v1/admin/spec-templates/:id [PUT]
// @Tags spec
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body spec.UpdateSpecTemplateReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=spec.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateSpecTemplate(ctx context.Context, c *app.RequestContext) {
	var req spec.UpdateSpecTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := spec_service.Get().UpdateSpecTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteSpecTemplate .
// @Summary DeleteSpecTemplate
// @Description // DeleteSpecTemplate .
// @router /api/v1/admin/spec-templates/:id [DELETE]
// @Tags spec
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body spec.DeleteSpecTemplateReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=spec.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteSpecTemplate(ctx context.Context, c *app.RequestContext) {
	var req spec.DeleteSpecTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := spec_service.Get().DeleteSpecTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListSpecOption .
// @Summary ListSpecOption
// @Description // ListSpecOption .
// @router /api/v1/admin/spec-templates/:templateId/options [GET]
// @Tags spec
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query spec.ListSpecOptionReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=spec.ListSpecOptionResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListSpecOption(ctx context.Context, c *app.RequestContext) {
	var req spec.ListSpecOptionReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := spec_service.Get().ListSpecOption(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// BatchSaveSpecOption .
// @Summary BatchSaveSpecOption
// @Description // BatchSaveSpecOption .
// @router /api/v1/admin/spec-templates/:templateId/options [POST]
// @Tags spec
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body spec.BatchSaveSpecOptionReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=spec.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func BatchSaveSpecOption(ctx context.Context, c *app.RequestContext) {
	var req spec.BatchSaveSpecOptionReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := spec_service.Get().BatchSaveSpecOption(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteSpecOption .
// @Summary DeleteSpecOption
// @Description // DeleteSpecOption .
// @router /api/v1/admin/spec-options/:id [DELETE]
// @Tags spec
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body spec.DeleteSpecOptionReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=spec.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteSpecOption(ctx context.Context, c *app.RequestContext) {
	var req spec.DeleteSpecOptionReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := spec_service.Get().DeleteSpecOption(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
