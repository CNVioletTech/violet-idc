package admin_config

import (
	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/biz/service/admin_config_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListConfig .
// @Summary ListConfig
// @Description // ListConfig .
// @router /api/v1/admin/config/list [GET]
// @Tags admin_config
// @Produce json
// @Param req query admin_config.ListConfigReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_config.ListConfigResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListConfig(ctx context.Context, c *app.RequestContext) {
	var req admin_config.ListConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_config_service.Get().ListConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetConfig .
// @Summary GetConfig
// @Description // GetConfig .
// @router /api/v1/admin/config/:key [GET]
// @Tags admin_config
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_config.GetConfigReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_config.ConfigInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetConfig(ctx context.Context, c *app.RequestContext) {
	var req admin_config.GetConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_config_service.Get().GetConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateConfig .
// @Summary CreateConfig
// @Description // CreateConfig .
// @router /api/v1/admin/config [PUT]
// @Tags admin_config
// @Accept json
// @Produce json
// @Param req body admin_config.CreateConfigReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_config.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateConfig(ctx context.Context, c *app.RequestContext) {
	var req admin_config.CreateConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_config_service.Get().CreateConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateConfig .
// @Summary UpdateConfig
// @Description // UpdateConfig .
// @router /api/v1/admin/config [POST]
// @Tags admin_config
// @Accept json
// @Produce json
// @Param req body admin_config.UpdateConfigReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_config.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateConfig(ctx context.Context, c *app.RequestContext) {
	var req admin_config.UpdateConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_config_service.Get().UpdateConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteConfig .
// @Summary DeleteConfig
// @Description // DeleteConfig .
// @router /api/v1/admin/config/:key [DELETE]
// @Tags admin_config
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_config.DeleteConfigReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_config.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteConfig(ctx context.Context, c *app.RequestContext) {
	var req admin_config.DeleteConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_config_service.Get().DeleteConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
