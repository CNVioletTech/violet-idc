package payment

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/alipay"
)

// fakeAlipay 进程内的模拟支付宝网关（这个环境连不上本机起的 TCP 服务，也不许连真支付宝）。
//
// 按支付宝开放平台的规则办事：
//   - 请求：表单参数除 sign 外按键升序 k=v& 拼接，用**应用公钥**按 RSA2 验签，验不过回 40002 invalid-signature；
//   - 应答：{"<method 点换下划线>_response": {...}, "sign": "..."}，sign 是对 response 那段 JSON 原文
//     用**支付宝私钥** RSA2 签的，插件那边用后台填的「支付宝公钥」验——验签不过插件拿不到结果。
//
// handlers 按 method 回业务字段；没注册的 method 回 40004 系统繁忙。
type fakeAlipay struct {
	t         *testing.T
	appKey    *rsa.PrivateKey // 商户应用私钥（插件用它签请求）
	alipayKey *rsa.PrivateKey // 支付宝私钥（网关用它签应答、签回调）

	mu       sync.Mutex
	requests []url.Values
	handlers map[string]func(biz map[string]any, form url.Values) map[string]any
}

func newFakeAlipay(t *testing.T) *fakeAlipay {
	t.Helper()
	appKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	aliKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAlipay{t: t, appKey: appKey, alipayKey: aliKey, handlers: map[string]func(map[string]any, url.Values) map[string]any{}}
	prev := alipay.HTTPClient
	alipay.HTTPClient = &http.Client{Transport: f}
	t.Cleanup(func() { alipay.HTTPClient = prev })
	return f
}

// pluginConfig 后台插件配置：应用私钥 + 支付宝公钥（模拟网关那一对）。
func (f *fakeAlipay) pluginConfig(extra map[string]string) map[string]string {
	pubDER, _ := x509.MarshalPKIXPublicKey(&f.alipayKey.PublicKey)
	cfg := map[string]string{
		"app_id":            "2021000000000001",
		"private_key":       string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(f.appKey)})),
		"alipay_public_key": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})),
		"notify_url":        "https://idc.example.com/api/v1/payments/alipay/notify",
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func (f *fakeAlipay) on(method string, h func(biz map[string]any, form url.Values) map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[method] = h
}

func (f *fakeAlipay) calls(method string) []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []url.Values
	for _, r := range f.requests {
		if r.Get("method") == method {
			out = append(out, r)
		}
	}
	return out
}

// signString 支付宝签名原文：除 except 里的键外按键升序 k=v 用 & 连接（值原样，不做 URL 编码），跳过空值。
func signString(v url.Values, except ...string) string {
	skip := map[string]bool{}
	for _, k := range except {
		skip[k] = true
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		if !skip[k] && v.Get(k) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+v.Get(k))
	}
	return strings.Join(parts, "&")
}

func rsa2Sign(t *testing.T, key *rsa.PrivateKey, data []byte) string {
	t.Helper()
	d := sha256.Sum256(data)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, d[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(sig)
}

func (f *fakeAlipay) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "openapi.alipay.com" || r.URL.Path != "/gateway.do" {
		return nil, fmt.Errorf("模拟网关只认 openapi.alipay.com/gateway.do，插件请求了 %s", r.URL)
	}
	body, _ := io.ReadAll(r.Body)
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return nil, err
	}
	for k, vs := range r.URL.Query() {
		for _, v := range vs {
			form.Add(k, v)
		}
	}
	f.mu.Lock()
	f.requests = append(f.requests, form)
	h := f.handlers[form.Get("method")]
	f.mu.Unlock()

	respKey := strings.ReplaceAll(form.Get("method"), ".", "_") + "_response"
	var biz map[string]any
	sig, _ := base64.StdEncoding.DecodeString(form.Get("sign"))
	d := sha256.Sum256([]byte(signString(form, "sign")))
	switch {
	case form.Get("sign_type") != "RSA2" || rsa.VerifyPKCS1v15(&f.appKey.PublicKey, crypto.SHA256, d[:], sig) != nil:
		// 支付宝验签失败时只回错误，不带 sign
		raw, _ := json.Marshal(map[string]any{respKey: map[string]any{"code": "40002", "msg": "Invalid Arguments", "sub_code": "isv.invalid-signature", "sub_msg": "验签出错"}})
		return f.reply(raw), nil
	case h == nil:
		biz = map[string]any{"code": "40004", "msg": "Business Failed", "sub_code": "ACQ.SYSTEM_ERROR", "sub_msg": "模拟网关没注册这个接口"}
	default:
		var bc map[string]any
		_ = json.Unmarshal([]byte(form.Get("biz_content")), &bc)
		biz = h(bc, form)
	}
	inner, _ := json.Marshal(biz)
	var buf bytes.Buffer
	fmt.Fprintf(&buf, `{"%s":%s,"sign":"%s"}`, respKey, inner, rsa2Sign(f.t, f.alipayKey, inner))
	return f.reply(buf.Bytes()), nil
}

func (f *fakeAlipay) reply(b []byte) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html;charset=utf-8"}},
		Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b))}
}

// notifyForm 构造一条支付宝异步通知（按支付宝规则用支付宝私钥签：剔除 sign、sign_type 后排序拼接）。
func (f *fakeAlipay) notifyForm(fields map[string]string) map[string][]string {
	v := url.Values{}
	for k, val := range fields {
		v.Set(k, val)
	}
	v.Set("sign_type", "RSA2")
	v.Set("sign", rsa2Sign(f.t, f.alipayKey, []byte(signString(v, "sign", "sign_type"))))
	return v
}

// bizOf 取一次请求的 biz_content。
func bizOf(t *testing.T, form url.Values) map[string]any {
	t.Helper()
	var bc map[string]any
	if err := json.Unmarshal([]byte(form.Get("biz_content")), &bc); err != nil {
		t.Fatalf("biz_content 不是 JSON: %v", err)
	}
	return bc
}

// setAlipayTransport 把支付宝客户端的请求指到某个模拟网关（同一个测试里建了两个时用）。
func setAlipayTransport(t *testing.T, f *fakeAlipay) {
	t.Helper()
	prev := alipay.HTTPClient
	alipay.HTTPClient = &http.Client{Transport: f}
	t.Cleanup(func() { alipay.HTTPClient = prev })
}
