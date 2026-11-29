package notification_config

import (
	"Printf/backend_template/biz/model/hertz/notification_config"
	"Printf/backend_template/biz/service/notification_config_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// CreateNotificationConfig .
// @Summary CreateNotificationConfig
// @Description // CreateNotificationConfig .
// @router /api/v1/admin/notification-configs [POST]
// @Tags notification_config
// @Accept json
// @Produce json
// @Param req body notification_config.CreateNotificationConfigReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=notification_config.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateNotificationConfig(ctx context.Context, c *app.RequestContext) {
	var req notification_config.CreateNotificationConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_config_service.Get().CreateNotificationConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetNotificationConfig .
// @Summary GetNotificationConfig
// @Description // GetNotificationConfig .
// @router /api/v1/admin/notification-configs/:id [GET]
// @Tags notification_config
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query notification_config.GetNotificationConfigReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=notification_config.NotificationConfigInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetNotificationConfig(ctx context.Context, c *app.RequestContext) {
	var req notification_config.GetNotificationConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_config_service.Get().GetNotificationConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListNotificationConfig .
// @Summary ListNotificationConfig
// @Description // ListNotificationConfig .
// @router /api/v1/admin/notification-configs [GET]
// @Tags notification_config
// @Produce json
// @Param req query notification_config.ListNotificationConfigReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=notification_config.ListNotificationConfigResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListNotificationConfig(ctx context.Context, c *app.RequestContext) {
	var req notification_config.ListNotificationConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_config_service.Get().ListNotificationConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateNotificationConfig .
// @Summary UpdateNotificationConfig
// @Description // UpdateNotificationConfig .
// @router /api/v1/admin/notification-configs/:id [PUT]
// @Tags notification_config
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body notification_config.UpdateNotificationConfigReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=notification_config.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateNotificationConfig(ctx context.Context, c *app.RequestContext) {
	var req notification_config.UpdateNotificationConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_config_service.Get().UpdateNotificationConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteNotificationConfig .
// @Summary DeleteNotificationConfig
// @Description // DeleteNotificationConfig .
// @router /api/v1/admin/notification-configs/:id [DELETE]
// @Tags notification_config
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body notification_config.DeleteNotificationConfigReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=notification_config.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteNotificationConfig(ctx context.Context, c *app.RequestContext) {
	var req notification_config.DeleteNotificationConfigReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_config_service.Get().DeleteNotificationConfig(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
