// Package captcha_service 人机验证的业务入口：选插件、看场景开关、从请求里取材料核验。
//
// 各业务点（登录/注册/发码/管理员登录）只调 Check(ctx, c, scene)，
// 用哪家验证码、当前场景要不要验，都在这里决定；插件实现见 plugins/captcha。
package captcha_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Scene 需要人机验证的场景。
type Scene string

const (
	SceneLogin      Scene = "login"
	SceneRegister   Scene = "register"
	SceneSendCode   Scene = "send_code"
	SceneAdminLogin Scene = "admin_login"
)

// builtinName 内置验证码插件名（与 plugins/captcha.SmartName 一致；这里不 import 插件包，避免环）。
const builtinName = "smart_captcha"

// Provider 当前生效的验证码插件。
//
// 顺序：后台指定且已启用 → 第一个已启用的验证码插件 → 内置图形验证码（不要求启用）。
// 内置的不看启用状态：验证码是登录安全的底线，不该因为运营没在插件页点"启用"就整体失效。
func Provider(ctx context.Context) plugin.CaptchaPlugin {
	s := authsetting.Load(ctx)
	if name := strings.TrimSpace(s.CaptchaProvider); name != "" {
		if p := enabledCaptcha(name); p != nil {
			return p
		}
		hlog.CtxWarnf(ctx, "captcha: configured provider %q not enabled, falling back", name)
	}
	if globals.PluginManager != nil {
		if p := globals.PluginManager.FirstEnabled(plugin.TypeCaptcha); p != nil {
			if cp, ok := p.(plugin.CaptchaPlugin); ok {
				return cp
			}
		}
	}
	if p, ok := plugin.Get(builtinName); ok {
		if cp, ok := p.(plugin.CaptchaPlugin); ok {
			return cp
		}
	}
	return nil
}

func enabledCaptcha(name string) plugin.CaptchaPlugin {
	p, ok := plugin.Get(name)
	if !ok || p.Manifest().Type != plugin.TypeCaptcha {
		return nil
	}
	if globals.PluginManager == nil || !globals.PluginManager.IsEnabled(name) {
		return nil
	}
	cp, ok := p.(plugin.CaptchaPlugin)
	if !ok {
		return nil
	}
	return cp
}

// Required 该场景是否要求人机验证。
// 环境变量 APP_SECURITY_CAPTCHA_LOGIN_ENABLED 是历史开关，为真时强制登录/注册都验。
func Required(ctx context.Context, scene Scene) bool {
	s := authsetting.Load(ctx)
	envForce := globals.Cfg != nil && globals.Cfg.Security.Captcha.LoginEnabled
	switch scene {
	case SceneLogin:
		return s.CaptchaLogin || envForce
	case SceneRegister:
		return s.CaptchaRegister || envForce
	case SceneSendCode:
		return s.CaptchaSendCode
	case SceneAdminLogin:
		return s.CaptchaAdminLogin
	}
	return false
}

// ClientConfig 给前端的渲染信息。
func ClientConfig(ctx context.Context) plugin.CaptchaClientConfig {
	p := Provider(ctx)
	if p == nil {
		return plugin.CaptchaClientConfig{Provider: "", Mode: plugin.CaptchaModeChallenge}
	}
	return p.ClientConfig(ctx)
}

// Challenge 出题（challenge 模式）。
func Challenge(ctx context.Context) (*plugin.CaptchaChallenge, error) {
	p := Provider(ctx)
	if p == nil {
		return nil, plugin.ErrCaptchaNoChallenge
	}
	return p.NewChallenge(ctx)
}

// Check 从请求里取验证材料并核验。场景未启用直接放行。
// 返回 code.Success 或 code.CaptchaVerifyFailed。
//
// "没带验证码"和"验证码填错了"共用同一个错误码：区分开来只会告诉刷接口的人
// 该补哪个字段，对正常用户没有信息量（前端本来就知道自己带没带）。
func Check(ctx context.Context, c *app.RequestContext, scene Scene) int {
	if !Required(ctx, scene) {
		return code.Success
	}
	return Verify(ctx, c)
}

// Verify 无视场景开关，强制核验请求里的验证材料。
func Verify(ctx context.Context, c *app.RequestContext) int {
	p := Provider(ctx)
	if p == nil {
		return code.CaptchaVerifyFailed
	}
	in := plugin.CaptchaInput{
		ID:       RequestField(c, "captcha_id", "captchaId"),
		Answer:   RequestField(c, "captcha_code", "captchaCode", "captcha_answer"),
		Token:    RequestField(c, "captcha_token", "captchaToken"),
		ClientIP: c.ClientIP(),
	}
	if in.ID == "" && in.Token == "" {
		return code.CaptchaVerifyFailed
	}
	if err := p.Verify(ctx, in); err != nil {
		if err != plugin.ErrCaptchaFailed {
			hlog.CtxWarnf(ctx, "captcha: %s verify error: %v", p.Manifest().Name, err)
		}
		return code.CaptchaVerifyFailed
	}
	return code.Success
}

// RequestField 依次从 query、表单、JSON 体里找字段。
//
// 三个来源都要看：登录既有 JSON 客户端也有表单客户端，而验证码字段不在 pb 定义里
// （RegisterReq 是生成代码，不能手改），只能这样旁路取。
func RequestField(c *app.RequestContext, names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(c.Query(name)); v != "" {
			return v
		}
		if v := strings.TrimSpace(c.PostForm(name)); v != "" {
			return v
		}
	}
	body := c.Request.Body()
	if len(body) == 0 {
		return ""
	}
	var payload map[string]any
	if sonic.Unmarshal(body, &payload) != nil {
		return ""
	}
	for _, name := range names {
		switch v := payload[name].(type) {
		case string:
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		case bool:
			if v {
				return "true"
			}
		case float64:
			if v != 0 {
				return "1"
			}
		case map[string]any:
			// 极验等 widget 的 token 允许直接给对象，这里序列化回字符串交给插件解析
			if b, err := sonic.Marshal(v); err == nil {
				return string(b)
			}
		}
	}
	return ""
}
