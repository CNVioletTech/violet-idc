package payment

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/url"
	"sort"
	"strings"
	"testing"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

type memStore map[string]plugin.State

func (m memStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m memStore) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// TestAlipayPagePayURL_WellFormed 需求表 #2「支付宝电脑端跳到 alipay.com/x/notFound.htm」的排查证据。
//
// 不连支付宝：用测试生成的密钥让插件拼出真实的 alipay.trade.page.pay 跳转地址，逐项核对
// 网关、方法、产品码、编码、签名与长度。全部成立，说明后端拼出来的地址本身没问题——
// 手机打开同一个地址能正常付款也印证这一点；电脑端 notFound 要从支付宝侧找原因（见报告）。
func TestAlipayPagePayURL_WellFormed(t *testing.T) {
	appKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(appKey)}))
	pubDER, _ := x509.MarshalPKIXPublicKey(&appKey.PublicKey) // 支付宝公钥这里只为让客户端建得起来，用哪把都行
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	prevPM, prevCfg := globals.PluginManager, globals.Cfg
	pm, err := plugin.NewManager(context.Background(), memStore{"alipay": {Name: "alipay", Enabled: true, Config: map[string]string{
		"app_id":            "2021000000000001",
		"private_key":       privPEM,
		"alipay_public_key": pubPEM,
		"notify_url":        "https://idc.example.com/api/v1/payments/alipay/notify",
		// gateway_url 留空 = 后台表单的默认值，走正式网关
	}}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	if globals.Cfg == nil {
		globals.Cfg = &config.Config{}
	}
	t.Cleanup(func() { globals.PluginManager, globals.Cfg = prevPM, prevCfg })

	res, err := alipayPlugin{}.CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject:    "账户充值 RCG1796396993378197000",
		OutTradeNo: "RCG1796396993378197000",
		Amount:     "100.00", Currency: "CNY", BaseAmount: "100.00",
		ReturnURL: "https://idc.example.com/console/billing/recharge",
	})
	if err != nil {
		t.Fatal(err)
	}
	if mode, _ := res.Presentation(); mode != plugin.PayModeRedirect {
		t.Fatalf("支付宝电脑网站支付应整页跳转，得到 pay_mode=%q", mode)
	}
	u, err := url.Parse(res.PayURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "openapi.alipay.com" || u.Path != "/gateway.do" {
		t.Fatalf("网关不对: %s://%s%s", u.Scheme, u.Host, u.Path)
	}
	q := u.Query()
	want := map[string]string{
		"app_id": "2021000000000001", "method": "alipay.trade.page.pay", "charset": "utf-8",
		"sign_type": "RSA2", "version": "1.0", "format": "JSON",
		"notify_url": "https://idc.example.com/api/v1/payments/alipay/notify",
		"return_url": "https://idc.example.com/console/billing/recharge",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("参数 %s=%q，应为 %q", k, q.Get(k), v)
		}
	}
	var biz map[string]any
	if err := sonic.UnmarshalString(q.Get("biz_content"), &biz); err != nil {
		t.Fatalf("biz_content 不是 JSON: %v", err)
	}
	for k, v := range map[string]string{
		"product_code": "FAST_INSTANT_TRADE_PAY", "out_trade_no": "RCG1796396993378197000",
		"total_amount": "100.00", "subject": "账户充值 RCG1796396993378197000",
	} {
		if biz[k] != v {
			t.Errorf("biz_content.%s=%v，应为 %q", k, biz[k], v)
		}
	}

	// 签名：支付宝开放平台规则——除 sign 外全部参数按键升序 k=v 用 & 连接（值不做 URL 编码），RSA2(SHA256)
	keys := make([]string, 0, len(q))
	for k := range q {
		if k != "sign" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, k+"="+q.Get(k))
	}
	sig, err := base64.StdEncoding.DecodeString(q.Get("sign"))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(strings.Join(pairs, "&")))
	if err := rsa.VerifyPKCS1v15(&appKey.PublicKey, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("按支付宝规则验签失败: %v", err)
	}

	// 长度：浏览器 / 支付宝 GET 都远没到上限（常见上限 8KB 起）
	if n := len(res.PayURL); n > 4000 {
		t.Fatalf("跳转地址 %d 字节，偏长", n)
	} else {
		t.Logf("page.pay 跳转地址长度 %d 字节；参数：%s", n, strings.Join(keys, ","))
	}
}
