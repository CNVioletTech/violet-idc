package user_real

import (
	"Printf/backend_template/biz/model/hertz/user_real"
	"Printf/backend_template/biz/service/user_real_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// GetMyRealStatus .
// @Summary GetMyRealStatus
// @Description // GetMyRealStatus .
// @router /api/v1/user/real/status [GET]
// @Tags user_real
// @Produce json
// @Param req query user_real.GetMyRealStatusReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=user_real.RealStatusInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetMyRealStatus(ctx context.Context, c *app.RequestContext) {
	// 这里用 Bind 而不是 BindAndValidate：本请求唯一的字段 user_id 带着 vd:"$>0"，
	// 但归属已改为只认令牌，这个字段不再作数（保留是因为移除要改 proto 并重新生成）。
	// 继续校验只会强迫客户端回传一个会被忽略的自己的 ID——正是这个洞的成因，
	// 而前端本来就没传，校验一开路这个接口对正常用户 100% 返回 400
	var req user_real.GetMyRealStatusReq
	if err := c.Bind(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_real_service.Get().GetMyRealStatus(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// SubmitRealApply .
// @Summary SubmitRealApply
// @Description // SubmitRealApply .
// @router /api/v1/user/real/apply [POST]
// @Tags user_real
// @Accept json
// @Produce json
// @Param req body user_real.SubmitRealApplyReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=user_real.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func SubmitRealApply(ctx context.Context, c *app.RequestContext) {
	var req user_real.SubmitRealApplyReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_real_service.Get().SubmitRealApply(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateDefaultReal .
// @Summary CreateDefaultReal
// @Description // CreateDefaultReal .
// @router /api/v1/user/real/default [POST]
// @Tags user_real
// @Accept json
// @Produce json
// @Param req body user_real.CreateDefaultRealReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=user_real.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateDefaultReal(ctx context.Context, c *app.RequestContext) {
	// 同 GetMyRealStatus：唯一的字段 user_id 已不再作数，vd:"$>0" 只会挡住空请求体。
	// SubmitRealApply 那边仍走 BindAndValidate——它的 r_name/r_kyc 校验是真的要留
	var req user_real.CreateDefaultRealReq
	if err := c.Bind(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_real_service.Get().CreateDefaultReal(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
