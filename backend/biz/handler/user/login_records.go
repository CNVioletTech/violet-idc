package user

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// MyLoginRecords GET /api/v1/user/login-records —— 个人中心「最近登录记录」。
//
// 只返回当前账号本人的记录（子账号看自己的，不看主账号的），最近 20 条，
// 不带失败原因和备注（理由见 login_audit_service.OwnRecord）。
//
// @Summary 本人最近登录记录
// @router /api/v1/user/login-records [GET]
// @Tags user
// @Produce json
// @Success 200 {object} utils.ApiResult{data=[]login_audit_service.OwnRecord} "成功返回"
func MyLoginRecords(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return
	}
	list, err := login_audit_service.ListOwnUserRecords(ctx, userID)
	if err != nil {
		hlog.CtxErrorf(ctx, "user login records: query failed userId=%d: %v", userID, err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, list)
}
