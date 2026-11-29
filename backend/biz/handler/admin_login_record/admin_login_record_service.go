package admin_login_record

import (
	"Printf/backend_template/biz/model/hertz/admin_login_record"
	"Printf/backend_template/biz/service/admin_login_record_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListLoginRecord .
// @Summary ListLoginRecord
// @Description // ListLoginRecord .
// @router /api/v1/admin/login-records [GET]
// @Tags admin_login_record
// @Produce json
// @Param req query admin_login_record.ListLoginRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_login_record.ListLoginRecordResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListLoginRecord(ctx context.Context, c *app.RequestContext) {
	var req admin_login_record.ListLoginRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_login_record_service.Get().ListLoginRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetLoginRecord .
// @Summary GetLoginRecord
// @Description // GetLoginRecord .
// @router /api/v1/admin/login-records/:id [GET]
// @Tags admin_login_record
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_login_record.GetLoginRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_login_record.LoginRecordInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetLoginRecord(ctx context.Context, c *app.RequestContext) {
	var req admin_login_record.GetLoginRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_login_record_service.Get().GetLoginRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteLoginRecord .
// @Summary DeleteLoginRecord
// @Description // DeleteLoginRecord .
// @router /api/v1/admin/login-records/:id [DELETE]
// @Tags admin_login_record
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_login_record.DeleteLoginRecordReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin_login_record.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteLoginRecord(ctx context.Context, c *app.RequestContext) {
	var req admin_login_record.DeleteLoginRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_login_record_service.Get().DeleteLoginRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
