package auth_service

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// 需求表 #9：注册页「发短信」和「注册」共用一个人机验证框，发完短信验证框换了新题，客户填完短信码点注册又被要求重做。
// 后端：带着手机号和短信码来、并且发码要人机验证时，注册不再要求人机验证（短信码照样核验）；其余情况照旧。
func registerWith(h *harness, body string) int {
	c := app.NewContext(0)
	c.Request.Header.SetContentTypeBytes([]byte("application/json"))
	c.Request.SetBody([]byte(body))
	_, ret := h.svc.Register(context.Background(), c, &auth.RegisterReq{Username: "captchauser", Password: "abc12345"})
	return ret
}

func TestRegister_SMSCodeStandsInForCaptcha(t *testing.T) {
	both := map[string]string{
		authsetting.KeyCaptchaRegister: "true",
		authsetting.KeyCaptchaSendCode: "true",
	}
	withRequire := func(base map[string]string, require string) map[string]string {
		kv := map[string]string{authsetting.KeyRegisterRequire: require}
		for k, v := range base {
			kv[k] = v
		}
		return kv
	}

	// 1. 发码要人机验证 + 带手机号和对的短信码、没带人机验证 → 注册成功
	h := newHarness(t, withRequire(both, authsetting.RequirePhone))
	h.codes["register:"+testPhone] = "112233"
	if ret := registerWith(h, `{"phone":"`+testPhone+`","sms_code":"112233"}`); ret != code.Success {
		t.Fatalf("带有效短信码应不再要求人机验证: %d", ret)
	}
	if h.users.FindByUsername(context.Background(), "captchauser") == nil {
		t.Fatal("应建了账号")
	}

	// 2. 短信码错了 → 注册失败（报验证码错，不是放过去）
	h = newHarness(t, withRequire(both, authsetting.RequirePhone))
	h.codes["register:"+testPhone] = "112233"
	if ret := registerWith(h, `{"phone":"`+testPhone+`","sms_code":"999999"}`); ret != code.VerifyCodeInvalid {
		t.Fatalf("短信码错了应注册失败: %d", ret)
	}
	if h.users.count() != 0 {
		t.Fatal("短信码错了不应建账号")
	}

	// 3. 不走短信（只有用户名密码）→ 照旧要人机验证
	h = newHarness(t, withRequire(both, authsetting.RequireNone))
	if ret := registerWith(h, `{}`); ret != code.CaptchaVerifyFailed {
		t.Fatalf("不走短信的注册照旧要人机验证: %d", ret)
	}

	// 4. 走邮箱验证码 → 照旧要人机验证（只放过短信）
	h = newHarness(t, withRequire(both, authsetting.RequireEmail))
	h.codes["register:a@example.com"] = "445566"
	if ret := registerWith(h, `{"email":"a@example.com","email_code":"445566"}`); ret != code.CaptchaVerifyFailed {
		t.Fatalf("邮箱注册照旧要人机验证: %d", ret)
	}

	// 5. 发码不要人机验证、注册要 → 短信码证明不了是人，照旧要人机验证
	h = newHarness(t, map[string]string{
		authsetting.KeyCaptchaRegister: "true",
		authsetting.KeyCaptchaSendCode: "false",
		authsetting.KeyRegisterRequire: authsetting.RequirePhone,
	})
	h.codes["register:"+testPhone] = "112233"
	if ret := registerWith(h, `{"phone":"`+testPhone+`","sms_code":"112233"}`); ret != code.CaptchaVerifyFailed {
		t.Fatalf("发码不要人机验证时短信码不能顶替: %d", ret)
	}

	// 6. 只带手机号、短信码空着 → 照旧要人机验证
	h = newHarness(t, withRequire(both, authsetting.RequirePhone))
	if ret := registerWith(h, `{"phone":"`+testPhone+`"}`); ret != code.CaptchaVerifyFailed {
		t.Fatalf("没带短信码照旧要人机验证: %d", ret)
	}
}
