package admin_real

import (
	"Printf/backend_template/biz/model/hertz/admin_real"
	"Printf/backend_template/biz/service/admin_real_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// UpdateRealStatus .
// @Summary UpdateRealStatus
// @Description // UpdateRealStatus .
// @router /api/v1/admin/reals/:id [PUT]
// @Tags admin_real
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin_real.UpdateRealStatusReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin_real.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateRealStatus(ctx context.Context, c *app.RequestContext) {
	var req admin_real.UpdateRealStatusReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_real_service.Get().UpdateRealStatus(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetUserKyc .
// @Summary GetUserKyc
// @Description // GetUserKyc .
// @router /api/v1/admin/reals/kyc/:user_id [GET]
// @Tags admin_real
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin_real.GetUserKycReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin_real.UserKycInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetUserKyc(ctx context.Context, c *app.RequestContext) {
	var req admin_real.GetUserKycReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_real_service.Get().GetUserKyc(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListReal .
// @router /api/v1/admin/reals [GET]
func ListReal(ctx context.Context, c *app.RequestContext) {
	var req admin_real.ListRealReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_real_service.Get().ListReal(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
