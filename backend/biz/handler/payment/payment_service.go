package payment

import (
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListPayment .
// @Summary AdminListPayment
// @Description // AdminListPayment .
// @router /api/v1/admin/payments [GET]
// @Tags payment
// @Produce json
// @Param req query payment.AdminListPaymentReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment.AdminListPaymentResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListPayment(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminListPaymentReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminListPayment(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminGetPayment .
// @Summary AdminGetPayment
// @Description // AdminGetPayment .
// @router /api/v1/admin/payments/:id [GET]
// @Tags payment
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query payment.AdminGetPaymentReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment.PaymentInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGetPayment(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminGetPaymentReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminGetPayment(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListRefund .
// @Summary AdminListRefund
// @Description // AdminListRefund .
// @router /api/v1/admin/refunds [GET]
// @Tags payment
// @Produce json
// @Param req query payment.AdminListRefundReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment.AdminListRefundResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListRefund(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminListRefundReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminListRefund(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminGetRefund .
// @Summary AdminGetRefund
// @Description // AdminGetRefund .
// @router /api/v1/admin/refunds/:id [GET]
// @Tags payment
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query payment.AdminGetRefundReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment.RefundInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGetRefund(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminGetRefundReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminGetRefund(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminApproveRefund .
// @Summary AdminApproveRefund
// @Description // AdminApproveRefund .
// @router /api/v1/admin/refunds/:id/approve [POST]
// @Tags payment
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body payment.AdminApproveRefundReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=payment.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminApproveRefund(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminApproveRefundReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminApproveRefund(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminRejectRefund .
// @Summary AdminRejectRefund
// @Description // AdminRejectRefund .
// @router /api/v1/admin/refunds/:id/reject [POST]
// @Tags payment
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body payment.AdminRejectRefundReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=payment.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminRejectRefund(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminRejectRefundReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminRejectRefund(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListTransactionRecord .
// @Summary AdminListTransactionRecord
// @Description // AdminListTransactionRecord .
// @router /api/v1/admin/transaction-records [GET]
// @Tags payment
// @Produce json
// @Param req query payment.AdminListTransactionRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment.AdminListTransactionRecordResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListTransactionRecord(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminListTransactionRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminListTransactionRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListPayment .
// @Summary ListPayment
// @Description // ListPayment .
// @router /api/v1/payments [GET]
// @Tags payment
// @Produce json
// @Param req query payment.ListPaymentReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment_service.ClientPaymentList} "成功返回分页列表（只含客户该看到的字段）"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListPayment(ctx context.Context, c *app.RequestContext) {
	var req payment.ListPaymentReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().ListPayment(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateRefund .
// @Summary CreateRefund
// @Description // CreateRefund .
// @router /api/v1/refunds [POST]
// @Tags payment
// @Accept json
// @Produce json
// @Param req body payment.CreateRefundReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=payment.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateRefund(ctx context.Context, c *app.RequestContext) {
	var req payment.CreateRefundReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().CreateRefund(ctx, c, &req)
	utils.Ok(ctx, c, code, utils.WithCreatedID(c, resp))
}

// ListRefund .
// @Summary ListRefund
// @Description // ListRefund .
// @router /api/v1/refunds [GET]
// @Tags payment
// @Produce json
// @Param req query payment.ListRefundReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment.ListRefundResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListRefund(ctx context.Context, c *app.RequestContext) {
	var req payment.ListRefundReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().ListRefund(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListTransactionRecord .
// @Summary ListTransactionRecord
// @Description // ListTransactionRecord .
// @router /api/v1/transaction-records [GET]
// @Tags payment
// @Produce json
// @Param req query payment.ListTransactionRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=payment.ListTransactionRecordResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListTransactionRecord(ctx context.Context, c *app.RequestContext) {
	var req payment.ListTransactionRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().ListTransactionRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminSyncPayment .
// @router /api/v1/admin/payments/:id/sync [POST]
func AdminSyncPayment(ctx context.Context, c *app.RequestContext) {
	var req payment.AdminSyncPaymentReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := payment_service.Get().AdminSyncPayment(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
