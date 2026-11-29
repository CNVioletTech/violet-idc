package admin_message

import (
	"Printf/backend_template/biz/model/hertz/admin_message"
	"Printf/backend_template/biz/service/admin_message_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// CreateMessage .
// @Summary CreateMessage
// @Description // CreateMessage .
// @router /api/v1/admin/messages [POST]
// @Tags admin_message
// @Accept json
// @Produce json
// @Param req body admin_message.CreateMessageReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_message.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateMessage(ctx context.Context, c *app.RequestContext) {
	var req admin_message.CreateMessageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_message_service.Get().CreateMessage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetMessage .
// @Summary GetMessage
// @Description // GetMessage .
// @router /api/v1/admin/messages/:id [GET]
// @Tags admin_message
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_message.GetMessageReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_message.MessageInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetMessage(ctx context.Context, c *app.RequestContext) {
	var req admin_message.GetMessageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_message_service.Get().GetMessage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListMessage .
// @Summary ListMessage
// @Description // ListMessage .
// @router /api/v1/admin/messages [GET]
// @Tags admin_message
// @Produce json
// @Param req query admin_message.ListMessageReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_message.ListMessageResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListMessage(ctx context.Context, c *app.RequestContext) {
	var req admin_message.ListMessageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_message_service.Get().ListMessage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateMessage .
// @Summary UpdateMessage
// @Description // UpdateMessage .
// @router /api/v1/admin/messages/:id [PUT]
// @Tags admin_message
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_message.UpdateMessageReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_message.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateMessage(ctx context.Context, c *app.RequestContext) {
	var req admin_message.UpdateMessageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_message_service.Get().UpdateMessage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteMessage .
// @Summary DeleteMessage
// @Description // DeleteMessage .
// @router /api/v1/admin/messages/:id [DELETE]
// @Tags admin_message
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_message.DeleteMessageReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_message.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteMessage(ctx context.Context, c *app.RequestContext) {
	var req admin_message.DeleteMessageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_message_service.Get().DeleteMessage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
