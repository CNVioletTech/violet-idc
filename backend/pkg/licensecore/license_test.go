package licensecore

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func samplePayload() Payload {
	return Payload{
		Jti: "lic_001", Product: "smart", Sub: "某某科技",
		Domain: "cloud.example.com", MachineID: "m-abc",
		Iat: time.Now().Unix(), Exp: time.Now().Add(24 * time.Hour).Unix(),
		Edition: "pro", Limits: map[string]int64{"max_instances": 500},
		Features: []string{"oem", "multi_currency"},
	}
}

func TestSignParseRoundTrip(t *testing.T) {
	pub, priv := keys(t)
	tok, err := Sign(samplePayload(), priv)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(tok, pub)
	if err != nil {
		t.Fatalf("验签失败: %v", err)
	}
	if got.Jti != "lic_001" || got.Product != "smart" || got.Limits["max_instances"] != 500 {
		t.Fatalf("内容不对: %+v", got)
	}
}

// 产出必须是标准 JWT 紧凑格式：三段 base64url，头里是 EdDSA。
// 这是跨语言的前提——Java/PHP 用现成 JWT 库直接就能验。
func TestTokenIsStandardJWT(t *testing.T) {
	_, priv := keys(t)
	tok, _ := Sign(samplePayload(), priv)
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("不是三段式: %d 段", len(parts))
	}
	hb, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("头不是 base64url: %v", err)
	}
	var h map[string]string
	if err := json.Unmarshal(hb, &h); err != nil {
		t.Fatalf("头不是 JSON: %v", err)
	}
	if h["alg"] != "EdDSA" || h["typ"] != "JWT" {
		t.Fatalf("头内容不对: %v", h)
	}
	// 不能有 padding：JWT 用的是 RawURLEncoding，带 = 的话别的库会拒
	if strings.ContainsAny(tok, "=+/") {
		t.Fatalf("token 含非 base64url 字符: %s", tok)
	}
}

// 改一个字节就必须验不过——这是整个体系的根基。
func TestTamperDetected(t *testing.T) {
	pub, priv := keys(t)
	tok, _ := Sign(samplePayload(), priv)
	parts := strings.Split(tok, ".")

	// 篡改 payload：把到期时间改到很久以后
	var p Payload
	pb, _ := base64.RawURLEncoding.DecodeString(parts[1])
	_ = json.Unmarshal(pb, &p)
	p.Exp = time.Now().Add(100 * 365 * 24 * time.Hour).Unix()
	nb, _ := json.Marshal(p)
	forged := parts[0] + "." + base64.RawURLEncoding.EncodeToString(nb) + "." + parts[2]

	if _, err := Parse(forged, pub); err != ErrBadSignature {
		t.Fatalf("篡改到期时间竟然通过了，err=%v", err)
	}
}

// 换一把公钥必须验不过：防止拿别人的证书套用。
func TestWrongKeyRejected(t *testing.T) {
	_, priv := keys(t)
	otherPub, _ := keys(t)
	tok, _ := Sign(samplePayload(), priv)
	if _, err := Parse(tok, otherPub); err != ErrBadSignature {
		t.Fatalf("用别的公钥竟然验过了: %v", err)
	}
}

// alg=none 与算法替换是 JWT 最经典的漏洞，必须拒绝。
func TestAlgConfusionRejected(t *testing.T) {
	pub, priv := keys(t)
	tok, _ := Sign(samplePayload(), priv)
	parts := strings.Split(tok, ".")

	for _, alg := range []string{"none", "HS256", "RS256"} {
		hb, _ := json.Marshal(map[string]string{"alg": alg, "typ": "JWT"})
		forged := base64.RawURLEncoding.EncodeToString(hb) + "." + parts[1] + "." + parts[2]
		if _, err := Parse(forged, pub); err != ErrBadAlg {
			t.Errorf("alg=%s 应被拒绝，实际 err=%v", alg, err)
		}
	}
}

func TestCheckExpiry(t *testing.T) {
	p := samplePayload()
	p.Exp = time.Now().Add(-time.Hour).Unix()
	err := p.Check(CheckContext{Product: "smart", Domain: "cloud.example.com", MachineID: "m-abc"})
	if err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("过期未被识别: %v", err)
	}
}

func TestCheckBindings(t *testing.T) {
	p := samplePayload()
	base := CheckContext{Product: "smart", Domain: "cloud.example.com", MachineID: "m-abc"}
	if err := p.Check(base); err != nil {
		t.Fatalf("绑定全对却报错: %v", err)
	}
	bad := base
	bad.Domain = "other.example.com"
	if err := p.Check(bad); err == nil {
		t.Fatal("域名不符未被识别")
	}
	bad = base
	bad.MachineID = "m-xyz"
	if err := p.Check(bad); err == nil {
		t.Fatal("机器码不符未被识别")
	}
	bad = base
	bad.Product = "other-product"
	if err := p.Check(bad); err == nil {
		t.Fatal("产品不符未被识别")
	}
}

func TestDomainMatch(t *testing.T) {
	cases := []struct {
		licensed, actual string
		want             bool
	}{
		{"cloud.example.com", "cloud.example.com", true},
		{"cloud.example.com", "CLOUD.Example.COM", true},           // 大小写
		{"cloud.example.com", "https://cloud.example.com/x", true}, // 带协议与路径
		{"cloud.example.com", "cloud.example.com:8443", true},      // 带端口
		{"cloud.example.com", "cloud.example.com.", true},          // 末尾点
		{"cloud.example.com", "other.example.com", false},
		{"*.example.com", "console.example.com", true},
		{"*.example.com", "api.example.com", true},
		{"*.example.com", "a.b.example.com", false}, // 通配只匹配一层
		{"*.example.com", "example.com", false},     // 通配不含裸域
		{"", "anything.com", true},                  // 不绑定
	}
	for _, c := range cases {
		if got := DomainMatch(c.licensed, c.actual); got != c.want {
			t.Errorf("DomainMatch(%q, %q) = %v, want %v", c.licensed, c.actual, got, c.want)
		}
	}
}

// 未来版本要拒绝：静默忽略读不懂的字段可能漏掉限制条款。
func TestFutureVersionRejected(t *testing.T) {
	pub, priv := keys(t)
	p := samplePayload()
	p.Ver = Version + 1
	tok, _ := Sign(p, priv)
	if _, err := Parse(tok, pub); err != ErrFutureVer {
		t.Fatalf("未来版本应被拒绝: %v", err)
	}
}
