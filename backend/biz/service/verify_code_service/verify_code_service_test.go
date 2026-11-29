package verify_code_service

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"

	"github.com/bytedance/sonic"
)

func TestNormalizeTarget(t *testing.T) {
	if v, c := NormalizeTarget(ChannelEmail, " Foo@Example.COM "); c != 0 || v != "foo@example.com" {
		t.Fatalf("email: %q %d", v, c)
	}
	if _, c := NormalizeTarget(ChannelEmail, "nope"); c == 0 {
		t.Fatal("bad email accepted")
	}
	if v, c := NormalizeTarget(ChannelSMS, "138 0000-1234"); c != 0 || v != "13800001234" {
		t.Fatalf("phone: %q %d", v, c)
	}
	if v, c := NormalizeTarget(ChannelSMS, "+85212345678"); c != 0 || v != "+85212345678" {
		t.Fatalf("intl phone: %q %d", v, c)
	}
	if _, c := NormalizeTarget(ChannelSMS, "12345"); c == 0 {
		t.Fatal("bad phone accepted")
	}
}

func TestVerifyConsumesAndLimitsTries(t *testing.T) {
	old := globals.CacheClient
	globals.CacheClient = cache.NewMemory("t", time.Minute)
	defer func() { globals.CacheClient = old }()
	ctx := context.Background()

	raw, _ := sonic.Marshal(stored{Code: "123456", Exp: time.Now().Add(time.Minute).Unix()})
	_ = globals.CacheClient.Set(ctx, codeKey(SceneLogin, ChannelEmail, "a@b.c"), string(raw), time.Minute)

	if Verify(ctx, SceneRegister, ChannelEmail, "a@b.c", "123456") {
		t.Fatal("scene must be isolated")
	}
	for i := 0; i < maxTries-1; i++ {
		if Verify(ctx, SceneLogin, ChannelEmail, "a@b.c", "000000") {
			t.Fatal("wrong code passed")
		}
	}
	if !Verify(ctx, SceneLogin, ChannelEmail, "a@b.c", "123456") {
		t.Fatal("correct code rejected before limit")
	}
	if Verify(ctx, SceneLogin, ChannelEmail, "a@b.c", "123456") {
		t.Fatal("code reusable")
	}

	// 再种一个，错满 maxTries 次后正确答案也不能过
	_ = globals.CacheClient.Set(ctx, codeKey(SceneLogin, ChannelEmail, "a@b.c"), string(raw), time.Minute)
	for i := 0; i < maxTries; i++ {
		Verify(ctx, SceneLogin, ChannelEmail, "a@b.c", "999999")
	}
	if Verify(ctx, SceneLogin, ChannelEmail, "a@b.c", "123456") {
		t.Fatal("code should be destroyed after max tries")
	}
}

func TestSendChannelUnavailable(t *testing.T) {
	old := globals.CacheClient
	globals.CacheClient = cache.NewMemory("t2", time.Minute)
	defer func() { globals.CacheClient = old }()
	if got := Send(context.Background(), SendRequest{Channel: ChannelEmail, Target: "a@b.c", Scene: SceneLogin}); got == 30050 {
		t.Fatal("should not succeed without a channel plugin")
	}
}

// 模板里的称呼：已知账号用昵称，未知（注册 / 自动注册）回落「用户」，过长截断。
func TestRecipientName(t *testing.T) {
	if got := recipientName("  "); got != "用户" {
		t.Fatalf("空称呼应回落「用户」: %q", got)
	}
	if got := recipientName("阿丽"); got != "阿丽" {
		t.Fatalf("昵称应原样使用: %q", got)
	}
	long := "一二三四五六七八九十一二三四五六七八九十多出来的"
	if got := recipientName(long); len([]rune(got)) != recipientNameMax {
		t.Fatalf("过长称呼应截到 %d 字: %q", recipientNameMax, got)
	}
}

// 设置密码场景只给已登录接口用：公开发码接口靠 ParseScene 解析参数，不能认它。
func TestSetPasswordSceneNotPublic(t *testing.T) {
	if _, ok := ParseScene(string(SceneSetPassword)); ok {
		t.Fatal("set_password 不应被 ParseScene 接受")
	}
	if SceneLabel(SceneSetPassword) != "设置密码" {
		t.Fatal("场景中文名不对")
	}
}
