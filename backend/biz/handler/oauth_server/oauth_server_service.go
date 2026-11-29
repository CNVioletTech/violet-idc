package oauth_server

import (
	"Printf/backend_template/biz/model/hertz/oauth_server"
	"Printf/backend_template/biz/service/oauth_server_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// GetAuthorizeInfo .
// @Summary GetAuthorizeInfo
// @Description // GetAuthorizeInfo .
// @router /api/v1/oauth/authorize [GET]
// @Tags oauth_server
// @Produce json
// @Param req query oauth_server.GetAuthorizeInfoReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=oauth_server.GetAuthorizeInfoResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetAuthorizeInfo(ctx context.Context, c *app.RequestContext) {
	var req oauth_server.GetAuthorizeInfoReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := oauth_server_service.Get().GetAuthorizeInfo(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ApproveAuthorize .
// @Summary ApproveAuthorize
// @Description // ApproveAuthorize .
// @router /api/v1/oauth/authorize/approve [POST]
// @Tags oauth_server
// @Accept json
// @Produce json
// @Param req body oauth_server.ApproveAuthorizeReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=oauth_server.ApproveAuthorizeResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ApproveAuthorize(ctx context.Context, c *app.RequestContext) {
	var req oauth_server.ApproveAuthorizeReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := oauth_server_service.Get().ApproveAuthorize(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ExchangeToken .
// @Summary ExchangeToken
// @Description // ExchangeToken .
// @router /api/v1/oauth/token [POST]
// @Tags oauth_server
// @Accept json
// @Produce json
// @Param req body oauth_server.OAuthTokenReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=oauth_server.OAuthTokenResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ExchangeToken(ctx context.Context, c *app.RequestContext) {
	var req oauth_server.OAuthTokenReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := oauth_server_service.Get().ExchangeToken(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetUserInfo .
// @Summary GetUserInfo
// @Description // GetUserInfo .
// @router /api/v1/oauth/userinfo [GET]
// @Tags oauth_server
// @Produce json
// @Success 200 {object} utils.ApiResult{data=oauth_server.OAuthUserInfoResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetUserInfo(ctx context.Context, c *app.RequestContext) {
	var req oauth_server.OAuthUserInfoReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := oauth_server_service.Get().GetUserInfo(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// RevokeToken .
// @Summary RevokeToken
// @Description // RevokeToken .
// @router /api/v1/oauth/revoke [POST]
// @Tags oauth_server
// @Accept json
// @Produce json
// @Param req body oauth_server.OAuthRevokeReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=oauth_server.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func RevokeToken(ctx context.Context, c *app.RequestContext) {
	var req oauth_server.OAuthRevokeReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := oauth_server_service.Get().RevokeToken(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
