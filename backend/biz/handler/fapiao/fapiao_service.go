package fapiao

import (
	"Printf/backend_template/biz/model/hertz/fapiao"
	"Printf/backend_template/biz/service/fapiao_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListInvoiceTitle .
// @Summary ListInvoiceTitle
// @Description // ListInvoiceTitle .
// @router /api/v1/invoice-titles [GET]
// @Tags fapiao
// @Produce json
// @Param req query fapiao.ListInvoiceTitleReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.ListInvoiceTitleResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListInvoiceTitle(ctx context.Context, c *app.RequestContext) {
	var req fapiao.ListInvoiceTitleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().ListInvoiceTitle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateInvoiceTitle .
// @Summary CreateInvoiceTitle
// @Description // CreateInvoiceTitle .
// @router /api/v1/invoice-titles [POST]
// @Tags fapiao
// @Accept json
// @Produce json
// @Param req body fapiao.CreateInvoiceTitleReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateInvoiceTitle(ctx context.Context, c *app.RequestContext) {
	var req fapiao.CreateInvoiceTitleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().CreateInvoiceTitle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateInvoiceTitle .
// @Summary UpdateInvoiceTitle
// @Description // UpdateInvoiceTitle .
// @router /api/v1/invoice-titles/:id [PUT]
// @Tags fapiao
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body fapiao.UpdateInvoiceTitleReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateInvoiceTitle(ctx context.Context, c *app.RequestContext) {
	var req fapiao.UpdateInvoiceTitleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().UpdateInvoiceTitle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteInvoiceTitle .
// @Summary DeleteInvoiceTitle
// @Description // DeleteInvoiceTitle .
// @router /api/v1/invoice-titles/:id [DELETE]
// @Tags fapiao
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body fapiao.DeleteInvoiceTitleReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=fapiao.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteInvoiceTitle(ctx context.Context, c *app.RequestContext) {
	var req fapiao.DeleteInvoiceTitleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().DeleteInvoiceTitle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateFapiaoRequest .
// @Summary CreateFapiaoRequest
// @Description // CreateFapiaoRequest .
// @router /api/v1/fapiao-requests [POST]
// @Tags fapiao
// @Accept json
// @Produce json
// @Param req body fapiao.CreateFapiaoRequestReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateFapiaoRequest(ctx context.Context, c *app.RequestContext) {
	var req fapiao.CreateFapiaoRequestReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().CreateFapiaoRequest(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListFapiaoRequest .
// @Summary ListFapiaoRequest
// @Description // ListFapiaoRequest .
// @router /api/v1/fapiao-requests [GET]
// @Tags fapiao
// @Produce json
// @Param req query fapiao.ListFapiaoRequestReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.ListFapiaoRequestResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListFapiaoRequest(ctx context.Context, c *app.RequestContext) {
	var req fapiao.ListFapiaoRequestReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().ListFapiaoRequest(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CancelFapiaoRequest .
// @Summary CancelFapiaoRequest
// @Description // CancelFapiaoRequest .
// @router /api/v1/fapiao-requests/:id/cancel [POST]
// @Tags fapiao
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body fapiao.CancelFapiaoRequestReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CancelFapiaoRequest(ctx context.Context, c *app.RequestContext) {
	var req fapiao.CancelFapiaoRequestReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().CancelFapiaoRequest(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListFapiaoRequest .
// @Summary AdminListFapiaoRequest
// @Description // AdminListFapiaoRequest .
// @router /api/v1/admin/fapiao-requests [GET]
// @Tags fapiao
// @Produce json
// @Param req query fapiao.AdminListFapiaoRequestReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.ListFapiaoRequestResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListFapiaoRequest(ctx context.Context, c *app.RequestContext) {
	var req fapiao.AdminListFapiaoRequestReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().AdminListFapiaoRequest(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminIssueFapiao .
// @Summary AdminIssueFapiao
// @Description // AdminIssueFapiao .
// @router /api/v1/admin/fapiao-requests/:id/issue [POST]
// @Tags fapiao
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body fapiao.AdminIssueFapiaoReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminIssueFapiao(ctx context.Context, c *app.RequestContext) {
	var req fapiao.AdminIssueFapiaoReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().AdminIssueFapiao(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminRejectFapiao .
// @Summary AdminRejectFapiao
// @Description // AdminRejectFapiao .
// @router /api/v1/admin/fapiao-requests/:id/reject [POST]
// @Tags fapiao
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body fapiao.AdminRejectFapiaoReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=fapiao.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminRejectFapiao(ctx context.Context, c *app.RequestContext) {
	var req fapiao.AdminRejectFapiaoReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := fapiao_service.Get().AdminRejectFapiao(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
