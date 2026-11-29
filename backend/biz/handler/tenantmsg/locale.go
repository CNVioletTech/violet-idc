package tenantmsg

import (
	"context"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/i18n"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// GetLocale GET /v1/locale
// 返回租户的语言偏好与可选语言。
//
// 这个偏好决定的是**异步发出的东西**用什么语言：邮件、短信、站内信。
// 页面本身的语言由前端自己切，不受它影响——两者独立是有意的：
// 用中文界面操作、但要求发英文邮件给海外同事，是合理需求。
func GetLocale(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var locale string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(locale, '') FROM tenants WHERE id = $1`, tid).Scan(&locale); err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if locale == "" {
		locale = i18n.Default
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"locale":    locale,
		"available": i18n.Supported(),
	})
}

// SetLocale PUT /v1/locale  body: {"locale":"en"}
func SetLocale(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var b struct {
		Locale string `json:"locale"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 不支持的语言直接拒绝：静默回落会让用户以为设成功了，
	// 然后一直收到中文邮件也不知道为什么。
	lang := i18n.Normalize(b.Locale)
	if lang == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE tenants SET locale = $2, updated_at = NOW() WHERE id = $1`, tid, lang); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"locale": lang})
}
