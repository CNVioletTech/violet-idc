package auth

import (
	"context"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/agreement_service"
	"Printf/backend_template/biz/service/auth_service"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// Options GET /api/v1/auth/options —— 登录 / 注册页渲染所需的公开配置。
//
// 前端据此决定：显示哪些登录页签、注册要不要填邮箱/手机号、
// 哪些动作前要弹验证码、验证码用哪家怎么渲染。全是公开信息，不含密钥。
func Options(ctx context.Context, c *app.RequestContext) {
	s := authsetting.Load(ctx)
	emailOK := verify_code_service.ChannelAvailable(verify_code_service.ChannelEmail)
	smsOK := verify_code_service.ChannelAvailable(verify_code_service.ChannelSMS)
	cc := captcha_service.ClientConfig(ctx)
	utils.Ok(ctx, c, code.Success, map[string]any{
		"login": map[string]any{
			"password":   s.LoginPassword,
			"email_code": s.LoginEmailCode && emailOK,
			"sms_code":   s.LoginSMSCode && smsOK,
			// 验证码登录时未注册的号码会不会自动建号（开关 + 开放注册 + 强制绑定 + 渠道可用）。
			// 登录页据此决定提示「验证后将自动注册」还是「收不到验证码，请先注册」。
			"auto_register_email": s.AutoRegisterVia(authsetting.ChannelEmail) && emailOK,
			"auto_register_sms":   s.AutoRegisterVia(authsetting.ChannelSMS) && smsOK,
		},
		"register": map[string]any{
			"enabled":         s.RegisterEnabled,
			"require":         s.RegisterRequire,
			"email_available": emailOK,
			"sms_available":   smsOK,
		},
		"captcha": map[string]any{
			"login":       captcha_service.Required(ctx, captcha_service.SceneLogin),
			"register":    captcha_service.Required(ctx, captcha_service.SceneRegister),
			"send_code":   captcha_service.Required(ctx, captcha_service.SceneSendCode),
			"admin_login": captcha_service.Required(ctx, captcha_service.SceneAdminLogin),
			"provider":    cc.Provider,
			"mode":        cc.Mode,
			"params":      cc.Params,
		},
		"code": map[string]any{
			"interval": int(s.CodeInterval.Seconds()),
			"length":   s.CodeLength,
		},
		// 用户协议 / 隐私政策：公告分类 agreement 的已发布文章；required 为真时登录注册必须勾选
		"agreements":         agreement_service.List(ctx),
		"agreement_required": agreement_service.Required(ctx),
		// 找回密码可用的渠道
		"reset": map[string]any{"email": emailOK, "sms": smsOK},
		// 管理端的开关。放在这个公开接口里而不是 /admin/info：后台的
		// 个人中心在拿到管理员资料之前就要决定「改密码」那一栏画不画，
		// 而这条信息本身不敏感 —— 它只说明这个站点开没开自助改密。
		"admin": map[string]any{"self_password": s.AdminSelfPassword},
	})
}

// ResetPassword POST /api/v1/auth/reset-password —— 通过邮箱 / 手机验证码找回密码。
func ResetPassword(ctx context.Context, c *app.RequestContext) {
	var req auth_service.ResetPasswordReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if strings.TrimSpace(req.Target) == "" || strings.TrimSpace(req.Code) == "" || req.NewPassword == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	utils.Ok(ctx, c, auth_service.Get().ResetPassword(ctx, c, &req), nil)
}

// Captcha GET /api/v1/auth/captcha（及旧路径 GET /api/v1/captcha）—— 出一道题。
//
// widget 类插件（极验/Turnstile）不出题，返回渲染配置让前端自己加载小组件。
func Captcha(ctx context.Context, c *app.RequestContext) {
	cc := captcha_service.ClientConfig(ctx)
	ch, err := captcha_service.Challenge(ctx)
	if err != nil {
		if err == plugin.ErrCaptchaNoChallenge {
			utils.Ok(ctx, c, code.CaptchaGenerateSuccess, map[string]any{
				"provider": cc.Provider, "mode": cc.Mode, "params": cc.Params,
			})
			return
		}
		utils.Error(ctx, c, code.CaptchaGenerateFailed)
		return
	}
	utils.Ok(ctx, c, code.CaptchaGenerateSuccess, map[string]any{
		"provider": cc.Provider, "mode": cc.Mode,
		"id": ch.ID, "kind": ch.Kind, "image": ch.Image, "prompt": ch.Prompt, "thumb": ch.Thumb,
		"width": ch.Width, "height": ch.Height, "expires_in": ch.ExpiresIn,
	})
}

// SendCode POST /api/v1/auth/send-code —— 未登录场景（登录 / 注册 / 找回密码）发验证码。
// 什么情况下真发、什么情况下静默回成功，见 auth_service.SendAuthCode。
func SendCode(ctx context.Context, c *app.RequestContext) {
	var req auth_service.SendCodeReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	ret, interval := auth_service.Get().SendAuthCode(ctx, c, &req)
	utils.Ok(ctx, c, ret, map[string]any{"interval": interval})
}

// CodeLogin POST /api/v1/auth/login/code —— 邮箱 / 手机验证码登录。
func CodeLogin(ctx context.Context, c *app.RequestContext) {
	var req auth_service.CodeLoginReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	req.Code = strings.TrimSpace(req.Code)
	if req.Code == "" || strings.TrimSpace(req.Target) == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	resp, ret := auth_service.Get().CodeLogin(ctx, c, &req)
	if resp != nil && resp.GetToken() != "" {
		middleware.SetUserAuthCookie(c, resp.GetToken(), parseExpire(resp.GetExpire()))
		utils.Ok(ctx, c, code.LoginSuccess, resp)
		return
	}
	utils.Ok(ctx, c, ret, nil)
}
