package admin_operation_record

import (
	"Printf/backend_template/biz/model/hertz/admin_operation_record"
	"Printf/backend_template/biz/service/admin_operation_record_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListOperationRecord .
// @Summary ListOperationRecord
// @Description // ListOperationRecord .
// @router /api/v1/admin/operation-records [GET]
// @Tags admin_operation_record
// @Produce json
// @Param req query admin_operation_record.ListOperationRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_operation_record.ListOperationRecordResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListOperationRecord(ctx context.Context, c *app.RequestContext) {
	var req admin_operation_record.ListOperationRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_operation_record_service.Get().ListOperationRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetOperationRecord .
// @Summary GetOperationRecord
// @Description // GetOperationRecord .
// @router /api/v1/admin/operation-records/:id [GET]
// @Tags admin_operation_record
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_operation_record.GetOperationRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_operation_record.OperationRecordInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetOperationRecord(ctx context.Context, c *app.RequestContext) {
	var req admin_operation_record.GetOperationRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_operation_record_service.Get().GetOperationRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteOperationRecord .
// @Summary DeleteOperationRecord
// @Description // DeleteOperationRecord .
// @router /api/v1/admin/operation-records/:id [DELETE]
// @Tags admin_operation_record
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_operation_record.DeleteOperationRecordReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_operation_record.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteOperationRecord(ctx context.Context, c *app.RequestContext) {
	var req admin_operation_record.DeleteOperationRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_operation_record_service.Get().DeleteOperationRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
