package migration_service

import (
	"testing"

	"Printf/backend_template/pkg/password"
)

func TestLegacyPasswordBridge(t *testing.T) {
	// 与 PHP 的 "###" . md5(md5($authCode . $pw)) 对齐：authcode=abc, pw=123456
	// php -r 'echo "###".md5(md5("abc"."123456"));'  →  ###057fa5c78d2bb0139a35a65011edc6dd
	if got := ZJMFHash("abc", "123456"); got != "###057fa5c78d2bb0139a35a65011edc6dd" {
		t.Fatalf("ZJMFHash = %s", got)
	}
	extra := map[string]any{"legacy_password": map[string]any{"scheme": "zjmf", "hash": ZJMFHash("abc", "123456"), "authcode": "abc"}}
	if !password.CheckLegacy(extra, "123456") {
		t.Fatal("正确密码应通过旧哈希校验")
	}
	if password.CheckLegacy(extra, "wrong") {
		t.Fatal("错误密码不应通过")
	}
	plain := map[string]any{"legacy_password": map[string]any{"scheme": "zjmf_plain", "hash": ZJMFPlainHash("abc", "pw"), "authcode": "abc"}}
	if !password.CheckLegacy(plain, "pw") {
		t.Fatal("zkeys 风格哈希应通过")
	}
	// 没有 authcode 无法校验
	noAuth := map[string]any{"legacy_password": map[string]any{"scheme": "zjmf", "hash": ZJMFHash("abc", "123456")}}
	if password.CheckLegacy(noAuth, "123456") {
		t.Fatal("缺 authcode 不应通过")
	}
	// 没有旧哈希的账号：恒 false
	if password.CheckLegacy(map[string]any{}, "123456") || password.CheckLegacy(nil, "x") {
		t.Fatal("无旧哈希应恒为 false")
	}
	// bcrypt 直接沿用
	h, _ := password.HashPassword("s3cret")
	bc := map[string]any{"legacy_password": map[string]any{"scheme": "bcrypt", "hash": h}}
	if !password.CheckLegacy(bc, "s3cret") {
		t.Fatal("bcrypt 旧哈希应通过")
	}
}
