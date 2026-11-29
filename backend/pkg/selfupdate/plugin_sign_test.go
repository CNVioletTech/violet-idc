package selfupdate

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func signPlugin(priv ed25519.PrivateKey, slug, version, sum string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, PluginSigningMessage(slug, version, sum)))
}

// 插件签名绑定 slug：同一把私钥给 a 签的包不能当 b 装；旧格式只在 allowLegacy 时放行且带提醒。
func TestVerifyPluginSignatureBindsSlug(t *testing.T) {
	pub, priv := newKeyPair(t)
	withReleaseKey(t, base64.StdEncoding.EncodeToString(pub))
	sum := strings.Repeat("cd", 32)

	good := signPlugin(priv, "fakepay", "1.0.0", sum)
	if err := VerifyPluginSignature("fakepay", "1.0.0", sum, good, false, false); err != nil {
		t.Fatalf("正确签名应通过: %v", err)
	}
	if err := VerifyPluginSignature("FakePay", "1.0.0", sum, good, false, false); err != nil {
		t.Fatalf("slug 大小写归一后应通过: %v", err)
	}
	if err := VerifyPluginSignature("otherpay", "1.0.0", sum, good, false, false); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("别的 slug 应被拒: %v", err)
	}
	legacy := sign(priv, "1.0.0", sum)
	if err := VerifyPluginSignature("fakepay", "1.0.0", sum, legacy, false, false); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("新安装不接受旧格式: %v", err)
	}
	if err := VerifyPluginSignature("fakepay", "1.0.0", sum, legacy, false, true); !errors.Is(err, ErrLegacyPluginSignature) {
		t.Fatalf("装载时旧格式应放行并带提醒: %v", err)
	}
}
