package usage

import (
	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/biz/service/usage_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListUsageRecord .
// @Summary AdminListUsageRecord
// @Description // AdminListUsageRecord .
// @router /api/v1/admin/usage-records [GET]
// @Tags usage
// @Produce json
// @Param req query usage.AdminListUsageRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=usage.AdminListUsageRecordResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListUsageRecord(ctx context.Context, c *app.RequestContext) {
	var req usage.AdminListUsageRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := usage_service.Get().AdminListUsageRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminCreateUsageRecord .
// @Summary AdminCreateUsageRecord
// @Description // AdminCreateUsageRecord .
// @router /api/v1/admin/usage-records [POST]
// @Tags usage
// @Accept json
// @Produce json
// @Param req body usage.AdminCreateUsageRecordReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=usage.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminCreateUsageRecord(ctx context.Context, c *app.RequestContext) {
	var req usage.AdminCreateUsageRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := usage_service.Get().AdminCreateUsageRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListUsageRecord .
// @Summary ListUsageRecord
// @Description // ListUsageRecord .
// @router /api/v1/usage-records [GET]
// @Tags usage
// @Produce json
// @Param req query usage.ListUsageRecordReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=usage.ListUsageRecordResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListUsageRecord(ctx context.Context, c *app.RequestContext) {
	var req usage.ListUsageRecordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := usage_service.Get().ListUsageRecord(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ReportUsage .
// @router /api/internal/usage/report [POST]
func ReportUsage(ctx context.Context, c *app.RequestContext) {
	var req usage.ReportUsageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := usage_service.Get().ReportUsage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// QueryUsage .
// @router /api/internal/usage/query [POST]
func QueryUsage(ctx context.Context, c *app.RequestContext) {
	var req usage.QueryUsageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := usage_service.Get().QueryUsage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
