package zjmfcompat

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"
)

func TestDecideAction(t *testing.T) {
	cases := []struct {
		prev, cur pushState
		want      string
	}{
		{pushState{}, pushState{Status: "Pending"}, ""},
		{pushState{}, pushState{Status: "Active", DueTime: 10}, "module_create"},
		{pushState{}, pushState{Status: "Failed"}, "module_create"},
		{pushState{Status: "Active", DueTime: 10}, pushState{Status: "Active", DueTime: 10}, ""},
		// 开通失败不是到头：后来重试开好了要补推，下游才会改回已开通
		{pushState{Status: "Failed", DueTime: 10}, pushState{Status: "Active", DueTime: 20, IP: "1.1.1.1"}, "module_create"},
		{pushState{Status: "Failed", DueTime: 10}, pushState{Status: "Pending"}, ""},
		{pushState{Status: "Failed", DueTime: 10}, pushState{Status: "Failed", DueTime: 20, IP: "1.1.1.1"}, ""},
		{pushState{Status: "Failed", DueTime: 10}, pushState{Status: "Deleted"}, "module_terminate"},
		{pushState{Status: "Active", DueTime: 10}, pushState{Status: "Suspended", DueTime: 10}, "module_suspend"},
		{pushState{Status: "Suspended", DueTime: 10}, pushState{Status: "Active", DueTime: 10}, "module_unsuspend"},
		{pushState{Status: "Active", DueTime: 10}, pushState{Status: "Deleted", DueTime: 10}, "module_terminate"},
		{pushState{Status: "Active", DueTime: 10}, pushState{Status: "Active", DueTime: 20}, "host_renew"},
		{pushState{Status: "Active", DueTime: 10, IP: "1.1.1.1"}, pushState{Status: "Active", DueTime: 10, IP: "2.2.2.2"}, "update_host"},
	}
	for i, tc := range cases {
		if got := decideAction(tc.prev, tc.cur); got != tc.want {
			t.Errorf("case %d: got %q want %q", i, got, tc.want)
		}
	}
}

// 加密格式必须能被魔方 UpstreamLogic::rsaDecrypt 解：base64 → 512 字节一块 → openssl_private_decrypt（PKCS#1 v1.5）。
func TestEncryptChunksRoundTrip(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048) // 测试用小一点；块大小按 key 长度算
	if err != nil {
		t.Fatal(err)
	}
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: must(x509.MarshalPKIXPublicKey(&key.PublicKey))})
	pub, err := parsePublicKey(string(pubPEM))
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte(strings.Repeat(`{"action":"module_create","host":{"id":7051,"status":"Active"}}`, 5)) // > 117 字节，多块
	enc, err := encryptChunks(pub, plain)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		t.Fatal(err)
	}
	block := key.Size()
	if len(raw)%block != 0 {
		t.Fatalf("ciphertext %d not multiple of key size %d", len(raw), block)
	}
	var out []byte
	for i := 0; i < len(raw); i += block {
		p, err := rsa.DecryptPKCS1v15(nil, key, raw[i:i+block])
		if err != nil {
			t.Fatalf("block %d: %v", i/block, err)
		}
		out = append(out, p...)
	}
	if string(out) != string(plain) {
		t.Fatalf("roundtrip mismatch")
	}
}

func TestGenerateKeypair(t *testing.T) {
	if testing.Short() {
		t.Skip("4096 位生成慢")
	}
	priv, pub, err := GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(priv, "-----BEGIN "+"PRIVATE KEY-----") || !strings.HasPrefix(pub, "-----BEGIN PUBLIC KEY-----") {
		t.Fatalf("unexpected PEM types")
	}
	if _, err := parsePublicKey(pub); err != nil {
		t.Fatal(err)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
