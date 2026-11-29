package notification_template

import (
	"Printf/backend_template/biz/model/hertz/notification_template"
	"Printf/backend_template/biz/service/notification_template_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// CreateNotificationTemplate .
// @Summary CreateNotificationTemplate
// @Description // CreateNotificationTemplate .
// @router /api/v1/admin/notification-templates [POST]
// @Tags notification_template
// @Accept json
// @Produce json
// @Param req body notification_template.CreateNotificationTemplateReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=notification_template.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateNotificationTemplate(ctx context.Context, c *app.RequestContext) {
	var req notification_template.CreateNotificationTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_template_service.Get().CreateNotificationTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetNotificationTemplate .
// @Summary GetNotificationTemplate
// @Description // GetNotificationTemplate .
// @router /api/v1/admin/notification-templates/:id [GET]
// @Tags notification_template
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query notification_template.GetNotificationTemplateReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=notification_template.NotificationTemplateInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetNotificationTemplate(ctx context.Context, c *app.RequestContext) {
	var req notification_template.GetNotificationTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_template_service.Get().GetNotificationTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListNotificationTemplate .
// @Summary ListNotificationTemplate
// @Description // ListNotificationTemplate .
// @router /api/v1/admin/notification-templates [GET]
// @Tags notification_template
// @Produce json
// @Param req query notification_template.ListNotificationTemplateReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=notification_template.ListNotificationTemplateResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListNotificationTemplate(ctx context.Context, c *app.RequestContext) {
	var req notification_template.ListNotificationTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_template_service.Get().ListNotificationTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateNotificationTemplate .
// @Summary UpdateNotificationTemplate
// @Description // UpdateNotificationTemplate .
// @router /api/v1/admin/notification-templates/:id [PUT]
// @Tags notification_template
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body notification_template.UpdateNotificationTemplateReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=notification_template.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateNotificationTemplate(ctx context.Context, c *app.RequestContext) {
	var req notification_template.UpdateNotificationTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_template_service.Get().UpdateNotificationTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteNotificationTemplate .
// @Summary DeleteNotificationTemplate
// @Description // DeleteNotificationTemplate .
// @router /api/v1/admin/notification-templates/:id [DELETE]
// @Tags notification_template
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body notification_template.DeleteNotificationTemplateReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=notification_template.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteNotificationTemplate(ctx context.Context, c *app.RequestContext) {
	var req notification_template.DeleteNotificationTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_template_service.Get().DeleteNotificationTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
