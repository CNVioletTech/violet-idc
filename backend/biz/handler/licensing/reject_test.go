package licensing

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/pkg/code"
	i18nutil "Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/licensecore"

	"github.com/bytedance/sonic"
	hconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"golang.org/x/text/language"
)

// 第四批 6（浏览器验收第 13 条）：吊销后点「立即验证」，提示是「请求参数错误：授权已被吊销」——
// 请求参数没错，是授权服务器明确拒绝了这份授权。拒绝时不再走 10003「请求参数错误」：
// 立即验证说「授权验证没通过：<服务器原话>」，激活说「激活失败：<服务器原话>」。
// 连不上授权服务器不是「拒绝」，不归这一条管；请求体本身不对照旧是请求参数错误。
func TestVerifyAndActivateRejectionWording(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := licensecore.Sign(licensecore.Payload{Jti: "r1", Product: "smart", Edition: "community",
		Domain: "cloud.example.com", Iat: time.Now().Add(-time.Hour).Unix(),
		Exp: time.Now().Add(14 * 24 * time.Hour).Unix()}, priv)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	reply := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	say := func(s string) { mu.Lock(); reply = s; mu.Unlock() }

	m, err := license.New(license.Options{Product: "smart", PublicKey: base64.StdEncoding.EncodeToString(pub),
		ServerURL: srv.URL, Domain: "cloud.example.com", Version: "2.6.3.0",
		StatePath: filepath.Join(t.TempDir(), "license.json")})
	if err != nil {
		t.Fatal(err)
	}
	license.SetGlobal(m)
	t.Cleanup(func() { license.SetGlobal(nil) })

	r := route.NewEngine(hconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath: root, AcceptLanguage: []language.Tag{language.Chinese}, DefaultLanguage: language.Chinese,
		FormatBundleFile: "json", UnmarshalFunc: sonic.Unmarshal, Loader: hertzI18n.LoaderFunc(loader),
	})))
	r.POST("/api/v1/admin/license/activate", Activate)
	r.POST("/api/v1/admin/license/refresh", Refresh)
	type result struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	post := func(path, body string) result {
		t.Helper()
		resp := ut.PerformRequest(r, http.MethodPost, path, &ut.Body{Body: strings.NewReader(body), Len: len(body)},
			ut.Header{Key: "Content-Type", Value: "application/json"}).Result()
		var out result
		if err := sonic.Unmarshal(resp.Body(), &out); err != nil {
			t.Fatalf("%v: %s", err, resp.Body())
		}
		return out
	}

	// 激活被拒（授权码不存在、已绑别的域名……）
	say(`{"ok":false,"message":"授权码不存在"}`)
	got := post("/api/v1/admin/license/activate", `{"license_id":"r1"}`)
	if got.Code != code.LicenseActivateFail || got.Message != "激活失败：授权码不存在" {
		t.Fatalf("激活被授权服务器拒绝时应是 %d「激活失败：授权码不存在」: %+v", code.LicenseActivateFail, got)
	}

	// 请求体本身不对：照旧是请求参数错误
	if got := post("/api/v1/admin/license/activate", `{"license_id":`); !strings.HasPrefix(got.Message, "请求参数错误") {
		t.Fatalf("请求体不对照旧是请求参数错误: %+v", got)
	}

	// 激活成功
	say(`{"ok":true,"token":"` + tok + `"}`)
	if got := post("/api/v1/admin/license/activate", `{"license_id":"r1"}`); got.Code != code.Success {
		t.Fatalf("激活应成功: %+v", got)
	}

	// 吊销后点「立即验证」
	say(`{"ok":false,"revoked":true,"message":"授权已被吊销"}`)
	got = post("/api/v1/admin/license/refresh", `{}`)
	if got.Code != code.LicenseCheckRejected || got.Message != "授权验证没通过：授权已被吊销" {
		t.Fatalf("立即验证被授权服务器拒绝时应是 %d「授权验证没通过：授权已被吊销」: %+v", code.LicenseCheckRejected, got)
	}
	if strings.Contains(got.Message, "请求参数错误") {
		t.Fatalf("不能再说请求参数错误: %+v", got)
	}

	// 别的拒绝（不带 revoked，比如域名不符）也一样
	say(`{"ok":false,"message":"域名与授权不符"}`)
	if got := post("/api/v1/admin/license/refresh", `{}`); got.Code != code.LicenseCheckRejected ||
		got.Message != "授权验证没通过：域名与授权不符" {
		t.Fatalf("其它拒绝也应是授权验证没通过: %+v", got)
	}

	// 连不上授权服务器不是「拒绝」：不说「没通过」
	srv.Close()
	if got := post("/api/v1/admin/license/refresh", `{}`); got.Code == code.LicenseCheckRejected ||
		strings.Contains(got.Message, "没通过") {
		t.Fatalf("连不上不是授权服务器拒绝: %+v", got)
	}
}
