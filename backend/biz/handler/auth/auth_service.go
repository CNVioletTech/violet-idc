package auth

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/biz/service/auth_service"
	"Printf/backend_template/biz/utils"
	"context"
	"time"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// Login .
// @Summary Login
// @Description // Login .
// @router /api/v1/auth/login [POST]
// @Tags auth
// @Accept json
// @Produce json
// @Param req body auth.LoginReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=auth.LoginResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func Login(ctx context.Context, c *app.RequestContext) {
	var req auth.LoginReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := auth_service.Get().Login(ctx, c, &req)
	if resp != nil && resp.GetToken() != "" {
		middleware.SetUserAuthCookie(c, resp.GetToken(), parseExpire(resp.GetExpire()))
	}
	utils.Ok(ctx, c, code, resp)
}

// Register .
// @Summary Register
// @Description // Register .
// @router /api/v1/auth/register [POST]
// @Tags auth
// @Accept json
// @Produce json
// @Param req body auth.RegisterReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=auth.RegisterResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func Register(ctx context.Context, c *app.RequestContext) {
	var req auth.RegisterReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := auth_service.Get().Register(ctx, c, &req)
	// 注册接口签发了令牌，但原先只把它放在 JSON 里、没有像登录那样下发 Cookie。
	// 前端现在以 HttpOnly Cookie 为准，于是"注册成功，正在登录…"之后下一次请求
	// 就是未登录，被路由守卫踢回登录页 —— 内测客户报的"注册后要重新登录"就是它。
	if resp != nil && resp.GetToken() != "" {
		middleware.SetUserAuthCookie(c, resp.GetToken(), parseExpire(resp.GetExpire()))
	}
	utils.Ok(ctx, c, code, resp)
}

// OAuthLogin .
// @Summary OAuthLogin
// @Description // OAuthLogin .
// @router /api/v1/auth/oauth/:provider [POST]
// @Tags auth
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body auth.OAuthLoginReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=auth.OAuthLoginResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func OAuthLogin(ctx context.Context, c *app.RequestContext) {
	var req auth.OAuthLoginReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := auth_service.Get().OAuthLogin(ctx, c, &req)
	if resp != nil && resp.GetToken() != "" {
		middleware.SetUserAuthCookie(c, resp.GetToken(), parseExpire(resp.GetExpire()))
	}
	utils.Ok(ctx, c, code, resp)
}

// GetOAuthURL .
// @Summary GetOAuthURL
// @Description // GetOAuthURL .
// @router /api/v1/auth/oauth/:provider/authorize [GET]
// @Tags auth
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query auth.GetOAuthURLReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=auth.GetOAuthURLResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetOAuthURL(ctx context.Context, c *app.RequestContext) {
	var req auth.GetOAuthURLReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := auth_service.Get().GetOAuthURL(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// OAuthCallback .
// @Summary OAuthCallback
// @Description // OAuthCallback .
// @router /api/v1/auth/oauth/:provider/callback [GET]
// @Tags auth
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query auth.OAuthCallbackReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=auth.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func OAuthCallback(ctx context.Context, c *app.RequestContext) {
	var req auth.OAuthCallbackReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := auth_service.Get().OAuthCallback(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// RefreshToken .
// @Summary RefreshToken
// @Description // RefreshToken .
// @router /api/v1/auth/refresh [POST]
// @Tags auth
// @Accept json
// @Produce json
// @Param req body auth.RefreshTokenReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=auth.RefreshTokenResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func RefreshToken(ctx context.Context, c *app.RequestContext) {
	var req auth.RefreshTokenReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := auth_service.Get().RefreshToken(ctx, c, &req)
	if resp != nil && resp.GetToken() != "" {
		middleware.SetUserAuthCookie(c, resp.GetToken(), parseExpire(resp.GetExpire()))
	}
	utils.Ok(ctx, c, code, resp)
}

// Logout .
// @Summary Logout
// @Description // Logout .
// @router /api/v1/auth/logout [POST]
// @Tags auth
// @Accept json
// @Produce json
// @Param req body auth.LogoutReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=auth.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func Logout(ctx context.Context, c *app.RequestContext) {
	var req auth.LogoutReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := auth_service.Get().Logout(ctx, c, &req)
	middleware.ClearUserAuthCookie(c)
	utils.Ok(ctx, c, code, resp)
}

// parseExpire 登录/刷新响应里的 expire 是 RFC3339 字符串；解析失败返回零值，
// Cookie 退化为会话级（令牌自身的 exp 仍然生效）。
func parseExpire(v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}
	}
	return t
}
