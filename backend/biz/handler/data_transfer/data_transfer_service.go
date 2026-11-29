package data_transfer

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/biz/service/data_transfer_service"
	"Printf/backend_template/biz/utils"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListTemplate .
// @Summary ListTemplate
// @Tags data_transfer
// @Produce json
// @Param req query data_transfer.ListTemplateReq true "query parameters"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/template/list [get]
func ListTemplate(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.ListTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().ListTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetTemplate .
// @Summary GetTemplate
// @Tags data_transfer
// @Produce json
// @Param id path integer true "模板ID"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/template/:id [get]
func GetTemplate(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.GetTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().GetTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateTemplate .
// @Summary CreateTemplate
// @Tags data_transfer
// @Accept json
// @Produce json
// @Param req body data_transfer.CreateTemplateReq true "request body"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/template [post]
func CreateTemplate(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.CreateTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().CreateTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateTemplate .
// @Summary UpdateTemplate
// @Tags data_transfer
// @Accept json
// @Produce json
// @Param req body data_transfer.UpdateTemplateReq true "request body"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/template [put]
func UpdateTemplate(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.UpdateTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().UpdateTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteTemplate .
// @Summary DeleteTemplate
// @Tags data_transfer
// @Produce json
// @Param id path integer true "模板ID"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/template/:id [delete]
func DeleteTemplate(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.DeleteTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().DeleteTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetTableSchema .
// @Summary GetTableSchema
// @Tags data_transfer
// @Produce json
// @Param table_name query string true "表名"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/schema [get]
func GetTableSchema(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.GetTableSchemaReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().GetTableSchema(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ExportData .
// @Summary ExportData
// @Tags data_transfer
// @Accept json
// @Produce application/octet-stream
// @Param req body data_transfer.ExportDataReq true "request body"
// @Success 200 {file} file "Excel 文件"
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/export [post]
func ExportData(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.ExportDataReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	_, code := data_transfer_service.Get().ExportData(ctx, c, &req)
	if code != 0 {
		utils.Error(ctx, c, code)
	}
	// code == 0 表示文件已直接流式发送，无需额外响应
}

// ImportPreview .
// @Summary ImportPreview
// @Tags data_transfer
// @Accept multipart/form-data
// @Produce json
// @Param template_id formData integer true "模板ID"
// @Param file formData file true "Excel 文件"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/import/preview [post]
func ImportPreview(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.ImportPreviewReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().ImportPreview(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ImportConfirm .
// @Summary ImportConfirm
// @Tags data_transfer
// @Accept json
// @Produce json
// @Param req body data_transfer.ImportConfirmReq true "request body"
// @Success 200 {object} utils.ApiResult
// @Failure 400 {object} utils.ApiResult
// @Router /api/v1/admin/data/import [post]
func ImportConfirm(ctx context.Context, c *app.RequestContext) {
	var req data_transfer.ImportConfirmReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := data_transfer_service.Get().ImportConfirm(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
