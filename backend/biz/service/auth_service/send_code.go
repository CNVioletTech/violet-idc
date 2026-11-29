package auth_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// SendCodeReq 未登录场景（登录 / 注册 / 找回密码）发验证码。
type SendCodeReq struct {
	Channel string `json:"channel"` // email / sms；留空按 target 格式判断
	Target  string `json:"target"`
	Scene   string `json:"scene"` // login / register / reset
}

// SendAuthCode 发码。返回业务码与重发间隔（秒）。
//
// 登录与找回密码场景：目标没绑定任何账号时**不发送但照样回成功**——回"未绑定"就是
// 一台免费的客户邮箱/手机号枚举器。唯一的例外是登录场景开了自动注册且该渠道满足
// 注册要求：那时未注册的号码本来就该收到码（核过即建号），对绑没绑一视同仁地发，
// 响应上同样看不出区别。注册场景反过来必须告知"已被占用"，否则用户填完一整页才发现注册不了。
func (s *AuthService) SendAuthCode(ctx context.Context, c *app.RequestContext, req *SendCodeReq) (int, int) {
	settings := authsetting.Load(ctx)
	interval := int(settings.CodeInterval.Seconds())

	scene, ok := verify_code_service.ParseScene(req.Scene)
	if !ok || scene == verify_code_service.SceneBind {
		return code.InvalidRequest, interval
	}
	ch, target, ret := ResolveChannelTarget(req.Channel, strings.TrimSpace(req.Target))
	if ret != code.Success {
		return ret, interval
	}
	// 自动注册打开时 settings.CaptchaSendCode 已被强制为真（见 authsetting.parse）
	if ret := captcha_service.Check(ctx, c, captcha_service.SceneSendCode); ret != code.Success {
		return ret, interval
	}

	var user *entity.User
	switch scene {
	case verify_code_service.SceneLogin, verify_code_service.SceneReset:
		if scene == verify_code_service.SceneLogin &&
			((ch == verify_code_service.ChannelEmail && !settings.LoginEmailCode) ||
				(ch == verify_code_service.ChannelSMS && !settings.LoginSMSCode)) {
			return code.LoginMethodDisabled, interval
		}
		if !s.fx.channelAvailable(ch) {
			return code.VerifyCodeChannelUnavailable, interval
		}
		user = s.findByContact(ctx, ch, target)
		if user == nil && !(scene == verify_code_service.SceneLogin && settings.AutoRegisterVia(string(ch))) {
			return code.VerifyCodeSent, interval
		}
	case verify_code_service.SceneRegister:
		if !settings.RegisterEnabled {
			return code.RegisterDisabled, interval
		}
		if !s.fx.channelAvailable(ch) {
			return code.VerifyCodeChannelUnavailable, interval
		}
		if s.findByContact(ctx, ch, target) != nil {
			if ch == verify_code_service.ChannelEmail {
				return code.EmailAlreadyBound, interval
			}
			return code.PhoneAlreadyBound, interval
		}
	}
	ret = s.fx.sendCode(ctx, verify_code_service.SendRequest{
		Channel: ch, Target: target, Scene: scene, ClientIP: c.ClientIP(),
		// 已有账号就用昵称称呼对方；注册 / 自动注册时还没有账号，留空 =「用户」
		RecipientName: DisplayName(user),
	})
	return ret, interval
}

// DisplayName 模板里称呼用户的名字：昵称，没有就用户名。nil → 空串。
func DisplayName(u *entity.User) string {
	if u == nil {
		return ""
	}
	if n := strings.TrimSpace(string(u.Nickname)); n != "" {
		return n
	}
	return u.Username
}
