package user

import (
	"Printf/backend_template/biz/model/hertz/user"
	"Printf/backend_template/biz/service/user_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListUser .
// @Summary ListUser
// @Description // ListUser .
// @router /api/v1/admin/users [GET]
// @Tags user
// @Produce json
// @Param req query user.ListUserReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=user.ListUserResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListUser(ctx context.Context, c *app.RequestContext) {
	var req user.ListUserReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_service.Get().ListUser(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetUser .
// @Summary GetUser
// @Description // GetUser .
// @router /api/v1/admin/users/:id [GET]
// @Tags user
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query user.GetUserReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=user.UserInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetUser(ctx context.Context, c *app.RequestContext) {
	var req user.GetUserReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_service.Get().GetUser(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateUser .
// @Summary CreateUser
// @Description // CreateUser .
// @router /api/v1/admin/users [POST]
// @Tags user
// @Accept json
// @Produce json
// @Param req body user.CreateUserReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=user.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateUser(ctx context.Context, c *app.RequestContext) {
	var req user.CreateUserReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_service.Get().CreateUser(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateUser .
// @Summary UpdateUser
// @Description // UpdateUser .
// @router /api/v1/admin/users/:id [PUT]
// @Tags user
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body user.UpdateUserReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=user.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateUser(ctx context.Context, c *app.RequestContext) {
	var req user.UpdateUserReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_service.Get().UpdateUser(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteUser .
// @Summary DeleteUser
// @Description // DeleteUser .
// @router /api/v1/admin/users/:id [DELETE]
// @Tags user
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body user.DeleteUserReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=user.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteUser(ctx context.Context, c *app.RequestContext) {
	var req user.DeleteUserReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := user_service.Get().DeleteUser(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
