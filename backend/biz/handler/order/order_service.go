package order

import (
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListOrder .
// @Summary AdminListOrder
// @Description // AdminListOrder .
// @router /api/v1/admin/orders [GET]
// @Tags order
// @Produce json
// @Param req query order.AdminListOrderReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=order.AdminListOrderResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListOrder(ctx context.Context, c *app.RequestContext) {
	var req order.AdminListOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().AdminListOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminGetOrder .
// @Summary AdminGetOrder
// @Description // AdminGetOrder .
// @router /api/v1/admin/orders/:id [GET]
// @Tags order
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query order.AdminGetOrderReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=order.OrderInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGetOrder(ctx context.Context, c *app.RequestContext) {
	var req order.AdminGetOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().AdminGetOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminUpdateOrder .
// @Summary AdminUpdateOrder
// @Description // AdminUpdateOrder .
// @router /api/v1/admin/orders/:id [PUT]
// @Tags order
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body order.AdminUpdateOrderReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUpdateOrder(ctx context.Context, c *app.RequestContext) {
	var req order.AdminUpdateOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().AdminUpdateOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminCancelOrder .
// @Summary AdminCancelOrder
// @Description // AdminCancelOrder .
// @router /api/v1/admin/orders/:id/cancel [POST]
// @Tags order
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body order.AdminCancelOrderReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminCancelOrder(ctx context.Context, c *app.RequestContext) {
	var req order.AdminCancelOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().AdminCancelOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListOrder .
// @Summary ListOrder
// @Description // ListOrder .
// @router /api/v1/orders [GET]
// @Tags order
// @Produce json
// @Param req query order.ListOrderReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=order.ListOrderResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListOrder(ctx context.Context, c *app.RequestContext) {
	var req order.ListOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().ListOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetOrder .
// @Summary GetOrder
// @Description // GetOrder .
// @router /api/v1/orders/:id [GET]
// @Tags order
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query order.GetOrderReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=order.OrderInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetOrder(ctx context.Context, c *app.RequestContext) {
	var req order.GetOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().GetOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateOrder .
// @Summary CreateOrder
// @Description // CreateOrder .
// @router /api/v1/orders [POST]
// @Tags order
// @Accept json
// @Produce json
// @Param req body order.CreateOrderReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateOrder(ctx context.Context, c *app.RequestContext) {
	var req order.CreateOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().CreateOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CancelOrder .
// @Summary CancelOrder
// @Description // CancelOrder .
// @router /api/v1/orders/:id/cancel [POST]
// @Tags order
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body order.CancelOrderReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CancelOrder(ctx context.Context, c *app.RequestContext) {
	var req order.CancelOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().CancelOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// PayOrder .
// @Summary PayOrder
// @Description // PayOrder .
// @router /api/v1/orders/:id/pay [POST]
// @Tags order
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body order.PayOrderReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.PayOrderResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func PayOrder(ctx context.Context, c *app.RequestContext) {
	var req order.PayOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().PayOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminCreateOrder .
// @Summary AdminCreateOrder
// @Description 管理端代客下单
// @router /api/v1/admin/orders [POST]
// @Tags order
// @Accept json
// @Produce json
// @Param req body order.AdminCreateOrderReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.OrderInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminCreateOrder(ctx context.Context, c *app.RequestContext) {
	var req order.AdminCreateOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().AdminCreateOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminAdjustOrder .
// @Summary AdminAdjustOrder
// @Description 管理端编辑待支付订单（应付金额 / 计费周期）
// @router /api/v1/admin/orders/:id/adjust [POST]
// @Tags order
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body order.AdminAdjustOrderReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.AdminAdjustOrderResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminAdjustOrder(ctx context.Context, c *app.RequestContext) {
	var req order.AdminAdjustOrderReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().AdminAdjustOrder(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminPayOrderByBalance .
// @Summary AdminPayOrderByBalance
// @Description 管理端用租户余额扣款
// @router /api/v1/admin/orders/:id/pay-balance [POST]
// @Tags order
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body order.AdminPayOrderByBalanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=order.OrderInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminPayOrderByBalance(ctx context.Context, c *app.RequestContext) {
	var req order.AdminPayOrderByBalanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := order_service.Get().AdminPayOrderByBalance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
