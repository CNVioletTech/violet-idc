package order

import (
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"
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
	// 每一项另加 offline_payment_rejected（同详情，不改 proto；2.6.0.0 跟进 #27）
	if resp != nil && pkgcode.IsSuccess(code) {
		utils.Ok(ctx, c, code, order_service.WithOfflineRejectedList(ctx, resp.List, resp.Count))
		return
	}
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
	// 原字段平铺，另加 offline_payment_rejected：最近一次线下付款被驳回时提示（不改 proto）
	if resp != nil && pkgcode.IsSuccess(code) {
		utils.Ok(ctx, c, code, order_service.WithOfflineRejected(ctx, resp))
		return
	}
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
	// 每一项另加 offline_payment_rejected（同详情，不改 proto；开放接口 /api/open/v1/orders 同一个 handler 也带；
	// 2.6.0.0 跟进 #27：客户订单页不用再对每张待支付订单单独查详情）
	if resp != nil && pkgcode.IsSuccess(code) {
		utils.Ok(ctx, c, code, order_service.WithOfflineRejectedList(ctx, resp.List, resp.Count))
		return
	}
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
	// 原字段平铺，另加 offline_payment_rejected：最近一次线下付款被驳回时提示客户（不改 proto）
	if resp != nil && pkgcode.IsSuccess(code) {
		utils.Ok(ctx, c, code, order_service.WithOfflineRejected(ctx, resp))
		return
	}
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

	resp, notice, routeNotice, code := order_service.Get().AdminCreateOrderWithNotices(ctx, c, &req)
	if (notice != nil || routeNotice != nil) && resp != nil {
		// 非阻断提示：订单字段原样平铺，另加 notice（客户未实名而可用区要求实名）/
		// route_notice（越过了线路的新购开关、停用、可见范围或可用区售罄）；没有的那个不出现
		utils.Ok(ctx, c, code, struct {
			*order.OrderInfo
			Notice      *order_service.AdminOrderNotice `json:"notice,omitempty"`
			RouteNotice *order_service.AdminOrderNotice `json:"route_notice,omitempty"`
		}{resp, notice, routeNotice})
		return
	}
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
