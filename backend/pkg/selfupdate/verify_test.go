package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withReleaseKey 临时换掉编译期内置的发布公钥。
// ReleasePublicKey 是包级变量（-ldflags 注入），用例之间必须还原，
// 否则测试顺序一变结论就变。
func withReleaseKey(t *testing.T, pub string) {
	t.Helper()
	old := ReleasePublicKey
	ReleasePublicKey = pub
	t.Cleanup(func() { ReleasePublicKey = old })
}

func newKeyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func sign(priv ed25519.PrivateKey, version, sum string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, SigningMessage(version, sum)))
}

// 路径一：签名正确 → 放行。
func TestVerifyAcceptsGoodSignature(t *testing.T) {
	pub, priv := newKeyPair(t)
	withReleaseKey(t, base64.StdEncoding.EncodeToString(pub))

	sum := strings.Repeat("ab", 32)
	info := &Info{Version: "1.4.2", SHA256: sum, Signature: sign(priv, "1.4.2", sum)}
	if err := verifyRelease(info, false); err != nil {
		t.Fatalf("正确签名应通过，实际: %v", err)
	}
	// 大写哈希也要认：签名原文里统一小写，验签方不能因为服务端写了大写就失败。
	info.SHA256 = strings.ToUpper(sum)
	if err := verifyRelease(info, false); err != nil {
		t.Fatalf("大写哈希应通过（原文统一小写），实际: %v", err)
	}
}

// 路径二：签名不对 → 拒绝。逐个改一处输入，每一处都必须挡下来。
func TestVerifyRejectsBadSignature(t *testing.T) {
	pub, priv := newKeyPair(t)
	withReleaseKey(t, base64.StdEncoding.EncodeToString(pub))

	sum := strings.Repeat("ab", 32)
	good := sign(priv, "1.4.2", sum)

	cases := []struct {
		name string
		info *Info
		want error
	}{
		{"没有签名", &Info{Version: "1.4.2", SHA256: sum}, ErrNoSignature},
		{"签名不是 base64", &Info{Version: "1.4.2", SHA256: sum, Signature: "!!!not-base64!!!"}, ErrBadSignature},
		{"换了别人的签名", &Info{Version: "1.4.2", SHA256: sum,
			Signature: base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))}, ErrBadSignature},
		// 下面两条是这个签名契约真正要挡的东西：把一条合法签名
		// 挪到别的版本号 / 别的包上去用。
		{"换了版本号", &Info{Version: "9.9.9", SHA256: sum, Signature: good}, ErrBadSignature},
		{"换了包（哈希变了）", &Info{Version: "1.4.2", SHA256: strings.Repeat("cd", 32),
			Signature: good}, ErrBadSignature},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// local 也一样拒绝：有公钥就必须验得过，宽松只对"没有公钥"生效。
			for _, local := range []bool{false, true} {
				err := verifyRelease(tc.info, local)
				if !errors.Is(err, tc.want) {
					t.Fatalf("local=%v 期望 %v，实际 %v", local, tc.want, err)
				}
			}
		})
	}
}

// 路径三：公钥缺失。非 local 必须拒绝（fail-closed），local 放行。
func TestVerifyWithoutReleaseKey(t *testing.T) {
	withReleaseKey(t, "")
	info := &Info{Version: "1.4.2", SHA256: strings.Repeat("ab", 32)}

	if err := verifyRelease(info, false); !errors.Is(err, ErrNoReleaseKey) {
		t.Fatalf("非 local 且无公钥必须拒绝升级，实际: %v", err)
	}
	if err := verifyRelease(info, true); err != nil {
		t.Fatalf("local 无公钥应只告警放行，实际: %v", err)
	}

	// 公钥注入错了（不是合法 base64 / 长度不对）属于构建配错，
	// local 也不能放行 —— 否则会出现"以为在验签、其实没验"的版本。
	for _, bad := range []string{"not-base64!!", base64.StdEncoding.EncodeToString([]byte("too-short"))} {
		withReleaseKey(t, bad)
		for _, local := range []bool{false, true} {
			if err := verifyRelease(info, local); !errors.Is(err, ErrBadReleaseKey) {
				t.Fatalf("坏公钥 %q local=%v 必须拒绝，实际: %v", bad, local, err)
			}
		}
	}
}

// 端到端：Download 在哈希通过之后仍会验签，失败时不留下任何文件。
func TestDownloadVerifiesSignature(t *testing.T) {
	body := []byte("这是升级包内容")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(body)
	}))
	defer srv.Close()
	raw := sha256.Sum256(body)
	sum := hex.EncodeToString(raw[:])

	pub, priv := newKeyPair(t)
	withReleaseKey(t, base64.StdEncoding.EncodeToString(pub))

	newDL := func() *Downloader {
		d := NewDownloader()
		d.client = srv.Client()
		return d
	}

	dir := t.TempDir()
	p, err := newDL().Download(context.Background(),
		&Info{URL: srv.URL, SHA256: sum, Version: "1.0.0", Signature: sign(priv, "1.0.0", sum)}, dir)
	if err != nil {
		t.Fatalf("签名正确的包应下载成功: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("下载的文件不存在")
	}

	// 哈希对得上但签名是别人的：必须拒绝。这正是 sha256 单独挡不住的那种攻击——
	// url 和 sha256 都来自更新服务器，它想让包是什么哈希就是什么哈希。
	_, otherPriv := newKeyPair(t)
	bad := &Info{URL: srv.URL, SHA256: sum, Version: "1.0.1",
		Signature: sign(otherPriv, "1.0.1", sum)}
	if _, err := newDL().Download(context.Background(), bad, dir); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("签名不对的包竟然通过了: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "update-1.0.1.pkg")); err == nil {
		t.Fatal("验签失败后不该留下升级包")
	}
	for _, e := range mustReadDir(t, dir) {
		if strings.HasSuffix(e, ".partial") {
			t.Errorf("验签失败后残留了半截文件: %s", e)
		}
	}
}

func mustReadDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// Check 阶段就该把"这个构建根本没法验签"报出来，而不是等下完几百 MB。
func TestCheckFailsClosedWithoutReleaseKey(t *testing.T) {
	withReleaseKey(t, "")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"has_update":true,"version":"1.4.2","url":"https://x/y.tar.gz","sha256":"aa"}`))
	}))
	defer srv.Close()

	c := NewChecker(srv.URL, "smart", "stable", "1.0.0")
	c.client = srv.Client()
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrNoReleaseKey) {
		t.Fatalf("无公钥时检查应直接失败，实际: %v", err)
	}

	// local 开发机上不该被这条挡住（没有发布私钥也要能调升级流程）。
	c.LocalDev = true
	info, err := c.Check(context.Background())
	if err != nil {
		t.Fatalf("local 应放行: %v", err)
	}
	if !info.HasUpdate {
		t.Error("应解析出有更新")
	}
}
