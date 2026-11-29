package billing

import (
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/service/billing_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListInvoice .
// @Summary AdminListInvoice
// @Description // AdminListInvoice .
// @router /api/v1/admin/invoices [GET]
// @Tags billing
// @Produce json
// @Param req query billing.AdminListInvoiceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=billing.AdminListInvoiceResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing.AdminListInvoiceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := billing_service.Get().AdminListInvoice(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminGetInvoice .
// @Summary AdminGetInvoice
// @Description // AdminGetInvoice .
// @router /api/v1/admin/invoices/:id [GET]
// @Tags billing
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query billing.AdminGetInvoiceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=billing.InvoiceInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGetInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing.AdminGetInvoiceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := billing_service.Get().AdminGetInvoice(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminVoidInvoice .
// @Summary AdminVoidInvoice
// @Description // AdminVoidInvoice .
// @router /api/v1/admin/invoices/:id/void [POST]
// @Tags billing
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body billing.AdminVoidInvoiceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=billing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminVoidInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing.AdminVoidInvoiceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := billing_service.Get().AdminVoidInvoice(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminAdjustInvoice .
// @Summary AdminAdjustInvoice
// @Description // AdminAdjustInvoice .
// @router /api/v1/admin/invoices/:id/adjust [POST]
// @Tags billing
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body billing.AdminAdjustInvoiceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=billing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminAdjustInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing.AdminAdjustInvoiceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := billing_service.Get().AdminAdjustInvoice(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListInvoice .
// @Summary ListInvoice
// @Description // ListInvoice .
// @router /api/v1/invoices [GET]
// @Tags billing
// @Produce json
// @Param req query billing.ListInvoiceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=billing.ListInvoiceResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing.ListInvoiceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := billing_service.Get().ListInvoice(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetInvoice .
// @Summary GetInvoice
// @Description // GetInvoice .
// @router /api/v1/invoices/:id [GET]
// @Tags billing
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query billing.GetInvoiceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=billing.InvoiceInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing.GetInvoiceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := billing_service.Get().GetInvoice(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// PayInvoice .
// @Summary PayInvoice
// @Description // PayInvoice .
// @router /api/v1/invoices/:id/pay [POST]
// @Tags billing
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body billing.PayInvoiceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=billing.PayInvoiceResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func PayInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing.PayInvoiceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := billing_service.Get().PayInvoice(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
