package authsetting

import (
	"context"
	"testing"
	"time"
)

func TestParseDefaults(t *testing.T) {
	s := Parse(nil)
	if !s.LoginPassword || !s.RegisterEnabled || s.RegisterRequire != RequireNone {
		t.Fatalf("defaults: %+v", s)
	}
	if s.CodeTTL != 10*time.Minute || s.CodeLength != 6 || s.CodeInterval != 60*time.Second {
		t.Fatalf("defaults numeric: %+v", s)
	}
	if s.CaptchaLogin || s.CaptchaRegister || !s.CaptchaSendCode {
		t.Fatalf("captcha defaults: %+v", s)
	}
}

func TestParseOverridesAndFallback(t *testing.T) {
	s := Parse(map[string]string{
		KeyLoginPassword:   "false",
		KeyRegisterRequire: "both",
		KeyCodeTTLMinutes:  "999", // 超出范围 → 出厂值
		KeyCodeLength:      "8",
		KeyCaptchaProvider: "geetest",
	})
	if s.LoginPassword || s.RegisterRequire != RequireBoth || s.CodeLength != 8 || s.CaptchaProvider != "geetest" {
		t.Fatalf("overrides: %+v", s)
	}
	if s.CodeTTL != 10*time.Minute {
		t.Fatalf("out-of-range should fall back: %v", s.CodeTTL)
	}
	if Parse(map[string]string{KeyRegisterRequire: "weird"}).RegisterRequire != RequireNone {
		t.Fatal("invalid require should fall back")
	}
}

// 管理员自助改密的开关：默认开着（否则升级上来的站点会突然改不了密码），
// 显式关掉才生效。
func TestAdminSelfPasswordSwitch(t *testing.T) {
	if !Parse(nil).AdminSelfPassword {
		t.Fatal("默认应该是开着的")
	}
	if Parse(map[string]string{KeyAdminSelfPassword: "false"}).AdminSelfPassword {
		t.Fatal("配成 false 应该关掉")
	}
	// 空值当没配 —— 走出厂值，而不是当成 false
	if !Parse(map[string]string{KeyAdminSelfPassword: ""}).AdminSelfPassword {
		t.Fatal("空值应该回落到出厂值")
	}
}

// 验证码登录自动注册：开关、开放注册、该渠道登录开关、强制绑定四者共同决定。
func TestAutoRegisterVia(t *testing.T) {
	base := map[string]string{KeyLoginCodeAutoRegister: "true"}
	with := func(extra map[string]string) Settings {
		kv := map[string]string{}
		for k, v := range base {
			kv[k] = v
		}
		for k, v := range extra {
			kv[k] = v
		}
		return Parse(kv)
	}
	if Parse(nil).AutoRegisterVia(ChannelSMS) || Parse(nil).LoginCodeAutoRegister {
		t.Fatal("出厂应当关闭")
	}
	cases := []struct {
		name       string
		kv         map[string]string
		sms, email bool
	}{
		{"none", nil, true, true},
		{"either", map[string]string{KeyRegisterRequire: RequireEither}, true, true},
		{"phone", map[string]string{KeyRegisterRequire: RequirePhone}, true, false},
		{"email", map[string]string{KeyRegisterRequire: RequireEmail}, false, true},
		{"both", map[string]string{KeyRegisterRequire: RequireBoth}, false, false},
		{"注册关闭", map[string]string{KeyRegisterEnabled: "false"}, false, false},
		{"短信登录关闭", map[string]string{KeyLoginSMSCode: "false"}, false, true},
		{"开关关闭", map[string]string{KeyLoginCodeAutoRegister: "false"}, false, false},
	}
	for _, c := range cases {
		s := with(c.kv)
		if got := s.AutoRegisterVia(ChannelSMS); got != c.sms {
			t.Errorf("%s: sms = %v, want %v", c.name, got, c.sms)
		}
		if got := s.AutoRegisterVia(ChannelEmail); got != c.email {
			t.Errorf("%s: email = %v, want %v", c.name, got, c.email)
		}
	}
	if with(nil).AutoRegisterVia("wechat") {
		t.Fatal("未知渠道不能自动注册")
	}
}

// 自动注册打开后，未注册号码也会真的收到短信：发码前的人机验证强制打开，
// 不管「发送验证码前需要人机验证」本身配的是什么。
func TestAutoRegisterForcesSendCodeCaptcha(t *testing.T) {
	if Parse(map[string]string{KeyCaptchaSendCode: "false"}).CaptchaSendCode {
		t.Fatal("没开自动注册时应尊重原开关")
	}
	if !Parse(map[string]string{KeyCaptchaSendCode: "false", KeyLoginCodeAutoRegister: "true"}).CaptchaSendCode {
		t.Fatal("开了自动注册，发码人机验证必须强制打开")
	}
}

func TestPrimeAndInvalidate(t *testing.T) {
	defer Invalidate()
	Prime(Settings{LoginCodeAutoRegister: true, RegisterRequire: RequireBoth})
	s := Load(context.Background())
	if !s.LoginCodeAutoRegister || s.RegisterRequire != RequireBoth {
		t.Fatalf("Prime 没生效: %+v", s)
	}
	Invalidate()
	if Load(context.Background()).LoginCodeAutoRegister {
		t.Fatal("Invalidate 之后应回到库里 / 出厂值")
	}
}
