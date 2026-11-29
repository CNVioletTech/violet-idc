package middleware

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	hertzI18n "github.com/hertz-contrib/i18n"
)

// VerifyLoginCaptcha 校验登录请求里的人机验证材料。
//
// 要不要验、用哪家验证码，都由 captcha_service 按后台「登录注册设置」决定
// （环境变量 APP_SECURITY_CAPTCHA_LOGIN_ENABLED 仍可强制打开）。
// 通过（或场景未启用）返回 code.Success，否则返回 code.CaptchaVerifyFailed。
func VerifyLoginCaptcha(ctx context.Context, c *app.RequestContext) int {
	return captcha_service.Check(ctx, c, captcha_service.SceneLogin)
}

// CaptchaFailedMessage 把验证码失败翻成可直接回给调用方的 i18n 文案。
func CaptchaFailedMessage(ctx context.Context) string {
	return hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.CaptchaVerifyFailed))
}
