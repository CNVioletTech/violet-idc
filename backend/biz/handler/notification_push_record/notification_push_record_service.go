package notification_push_record

import (
	"Printf/backend_template/biz/model/hertz/notification_push_record"
	"Printf/backend_template/biz/service/notification_push_record_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// CreateNotificationPushRecord .
// @Summary CreateNotificationPushRecord
// @Description // CreateNotificationPushRecord .
// @router /api/v1/admin/notification-push-records [POST]
// @Tags notification_push_record
// @Accept json
// @Produce json
// @Param req body notification_push_record.CreateNotificationPushRecordReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=notification_push_record.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateNotificationPushRecord(ctx context.Context, c *app.RequestContext) {
	var req notification_push_record.CreateNotificationPushRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_push_record_service.Get().CreateNotificationPushRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetNotificationPushRecord .
// @Summary GetNotificationPushRecord
// @Description // GetNotificationPushRecord .
// @router /api/v1/admin/notification-push-records/:id [GET]
// @Tags notification_push_record
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query notification_push_record.GetNotificationPushRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=notification_push_record.NotificationPushRecordInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetNotificationPushRecord(ctx context.Context, c *app.RequestContext) {
	var req notification_push_record.GetNotificationPushRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_push_record_service.Get().GetNotificationPushRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListNotificationPushRecord .
// @Summary ListNotificationPushRecord
// @Description // ListNotificationPushRecord .
// @router /api/v1/admin/notification-push-records [GET]
// @Tags notification_push_record
// @Produce json
// @Param req query notification_push_record.ListNotificationPushRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=notification_push_record.ListNotificationPushRecordResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListNotificationPushRecord(ctx context.Context, c *app.RequestContext) {
	var req notification_push_record.ListNotificationPushRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_push_record_service.Get().ListNotificationPushRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateNotificationPushRecord .
// @Summary UpdateNotificationPushRecord
// @Description // UpdateNotificationPushRecord .
// @router /api/v1/admin/notification-push-records/:id [PUT]
// @Tags notification_push_record
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body notification_push_record.UpdateNotificationPushRecordReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=notification_push_record.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateNotificationPushRecord(ctx context.Context, c *app.RequestContext) {
	var req notification_push_record.UpdateNotificationPushRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_push_record_service.Get().UpdateNotificationPushRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteNotificationPushRecord .
// @Summary DeleteNotificationPushRecord
// @Description // DeleteNotificationPushRecord .
// @router /api/v1/admin/notification-push-records/:id [DELETE]
// @Tags notification_push_record
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body notification_push_record.DeleteNotificationPushRecordReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=notification_push_record.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteNotificationPushRecord(ctx context.Context, c *app.RequestContext) {
	var req notification_push_record.DeleteNotificationPushRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := notification_push_record_service.Get().DeleteNotificationPushRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
