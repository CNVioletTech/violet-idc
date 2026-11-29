package admin

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/service/admin_service"
	"Printf/backend_template/biz/utils"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	_ "Printf/backend_template/biz/service"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// AdminLogin .
// @Summary AdminLogin
// @Description // AdminLogin .
// @router /api/v1/admin/login [POST]
// @Tags admin
// @Accept json
// @Produce json
// @Param req body admin.AdminLoginReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin.AdminLoginResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminLogin(ctx context.Context, c *app.RequestContext) {
	var req admin.AdminLoginReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().AdminLogin(ctx, c, &req)
	if resp != nil && resp.GetToken() != "" {
		middleware.SetAdminAuthCookie(c, resp.GetToken(), adminExpire(resp.GetExpire()))
	}
	utils.Ok(ctx, c, code, resp)
}

// GetAdminInfo .
// @Summary GetAdminInfo
// @Description // GetAdminInfo .
// @router /api/v1/admin/info [GET]
// @Tags admin
// @Produce json
// @Success 200 {object} utils.ApiResult{data=admin.AdminInfoResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetAdminInfo(ctx context.Context, c *app.RequestContext) {
	resp, code := admin_service.Get().GetAdminInfo(ctx, c)
	utils.Ok(ctx, c, code, resp)
}

// ListAdmin .
// @Summary ListAdmin
// @Description // ListAdmin .
// @router /api/v1/admin/admins [GET]
// @Tags admin
// @Produce json
// @Param req query admin.ListAdminReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin.ListAdminResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListAdmin(ctx context.Context, c *app.RequestContext) {
	var req admin.ListAdminReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().ListAdmin(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetAdmin .
// @Summary GetAdmin
// @Description // GetAdmin .
// @router /api/v1/admin/admins/:id [GET]
// @Tags admin
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query admin.GetAdminReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=admin.AdminInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetAdmin(ctx context.Context, c *app.RequestContext) {
	var req admin.GetAdminReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().GetAdmin(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateAdmin .
// @Summary CreateAdmin
// @Description // CreateAdmin .
// @router /api/v1/admin/admins [POST]
// @Tags admin
// @Accept json
// @Produce json
// @Param req body admin.CreateAdminReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateAdmin(ctx context.Context, c *app.RequestContext) {
	var req admin.CreateAdminReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().CreateAdmin(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpdateAdmin .
// @Summary UpdateAdmin
// @Description // UpdateAdmin .
// @router /api/v1/admin/admins/:id [PUT]
// @Tags admin
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin.UpdateAdminReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateAdmin(ctx context.Context, c *app.RequestContext) {
	var req admin.UpdateAdminReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().UpdateAdmin(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteAdmin .
// @Summary DeleteAdmin
// @Description // DeleteAdmin .
// @router /api/v1/admin/admins/:id [DELETE]
// @Tags admin
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin.DeleteAdminReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=admin.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteAdmin(ctx context.Context, c *app.RequestContext) {
	var req admin.DeleteAdminReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().DeleteAdmin(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// SetupTotp .
// @Summary SetupTotp
// @Description // SetupTotp .
// @router /api/v1/admin/totp/setup [POST]
// @Tags admin
// @Accept json
// @Produce json
// @Success 200 {object} utils.ApiResult{data=admin.SetupTotpResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func SetupTotp(ctx context.Context, c *app.RequestContext) {
	resp, code := admin_service.Get().SetupTotp(ctx, c)
	utils.Ok(ctx, c, code, resp)
}

// VerifyTotp .
// @Summary VerifyTotp
// @Description // VerifyTotp .
// @router /api/v1/admin/totp/verify [POST]
// @Tags admin
// @Accept json
// @Produce json
// @Param req body admin.VerifyTotpReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func VerifyTotp(ctx context.Context, c *app.RequestContext) {
	var req admin.VerifyTotpReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().VerifyTotp(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// adminUpdateUserBodyFields 是 PATCH /api/v1/admin/users/:user_id 唯一支持的请求体字段，
// 取自 idl/hertz/admin/admin.proto 的 AdminUpdateUserReq（只有 nickname / username）。
var adminUpdateUserBodyFields = map[string]struct{}{
	"nickname": {},
	"username": {},
}

// AdminUpdateUser .
// @Summary AdminUpdateUser
// @Description // AdminUpdateUser .
// @router /api/v1/admin/users/:user_id [PATCH]
// @Tags admin
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin.AdminUpdateUserReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
//
// 这条 PATCH 只能改 nickname / username：AdminUpdateUserReq 里就这两个字段。
// hz 绑定会把请求体里其余字段静默丢弃，早先传 status 会返回"操作成功"却什么都没改，
// 调用方以为禁用了用户其实没有。要改 status 等字段请走 PUT /api/v1/admin/users/:id
// （user 模块的 UpdateUser，字段全）。这里显式拒绝未声明字段，把假成功变成明确报错。
// 该路由目前无调用方（前端统一走 PUT），删除它需要改 proto 并重跑 hz 代码生成，
// 风险大于收益，故保留并加固。
func AdminUpdateUser(ctx context.Context, c *app.RequestContext) {
	if err := rejectUnknownBodyFields(c.Request.Body(), adminUpdateUserBodyFields,
		"请改用 PUT /api/v1/admin/users/:id"); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	var req admin.AdminUpdateUserReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().AdminUpdateUser(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// rejectUnknownBodyFields 检出请求体里接口未声明的字段。
// 只在请求体是 JSON 对象时生效；解析不了就放行，交给 BindAndValidate 去报错，
// 避免把 form / 空体等其它合法形态误判成参数错误。
func rejectUnknownBodyFields(body []byte, allowed map[string]struct{}, hint string) error {
	if len(body) == 0 {
		return nil
	}
	var raw map[string]any
	if err := sonic.Unmarshal(body, &raw); err != nil {
		return nil
	}
	unknown := make([]string, 0, len(raw))
	for k := range raw {
		if _, ok := allowed[k]; !ok {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return fmt.Errorf("该接口不支持字段 %s，%s", strings.Join(unknown, "、"), hint)
}

// AdminResetUserPassword .
// @Summary AdminResetUserPassword
// @Description // AdminResetUserPassword .
// @router /api/v1/admin/users/:user_id/reset-password [POST]
// @Tags admin
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body admin.AdminResetUserPasswordReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=admin.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminResetUserPassword(ctx context.Context, c *app.RequestContext) {
	var req admin.AdminResetUserPasswordReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := admin_service.Get().AdminResetUserPassword(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// adminExpire 响应里的 expire 是 RFC3339 字符串；解析失败 Cookie 退化为会话级。
func adminExpire(v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}
	}
	return t
}
