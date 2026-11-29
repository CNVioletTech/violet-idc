package extplugin

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/pkg/extplugin/extplugintest"
	"Printf/backend_template/pkg/plugin"
)

func TestSignAndManifest(t *testing.T) {
	fake, srv := extplugintest.New("s3cret")
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Secret: "s3cret", AllowPrivate: true}
	mf, err := c.FetchManifest(context.Background())
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if mf.Name != "fakepay" || mf.Type != plugin.TypePayment || mf.Contract != ContractVersion {
		t.Fatalf("manifest = %+v", mf)
	}
	if err := mf.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Health(context.Background()); err != nil {
		t.Fatalf("health: %v", err)
	}
	// 错误密钥必须被拒
	bad := &Client{BaseURL: srv.URL, Secret: "wrong", AllowPrivate: true}
	if _, err := bad.FetchManifest(context.Background()); err == nil {
		t.Fatal("错误密钥也能读清单")
	}
	_ = fake
}

func TestPaymentAdapter(t *testing.T) {
	fake, srv := extplugintest.New("s3cret")
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Secret: "s3cret", AllowPrivate: true}
	mf, _ := c.FetchManifest(context.Background())
	cfg := map[string]string{"merchant_id": "m1", "api_key": "k"}
	p, err := New(mf, c, func(string) map[string]string { return cfg })
	if err != nil {
		t.Fatal(err)
	}
	pp, ok := p.(plugin.PaymentPlugin)
	if !ok {
		t.Fatal("not a PaymentPlugin")
	}
	if e, ok := p.(plugin.External); !ok || !e.ExternalPlugin() {
		t.Fatal("should be external")
	}
	res, err := pp.CreatePayment(context.Background(), plugin.PaymentRequest{Subject: "x", OutTradeNo: "PAY1", Amount: "10.00", Currency: "CNY", BaseAmount: "10.00"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasSuffix(res.PayURL, "/PAY1") || res.ChargedAmount != "10.00" || res.ChargedCurrency != "CNY" {
		t.Fatalf("result = %+v", res)
	}
	if got := fake.Calls[len(fake.Calls)-1]; got.Path != "/payment/create" || got.Body["base_amount"] != "10.00" {
		t.Fatalf("call = %+v", got)
	}
	// 未配置商户号：插件的 message 原话要透出
	cfg = map[string]string{}
	if _, err := pp.CreatePayment(context.Background(), plugin.PaymentRequest{OutTradeNo: "PAY2", Amount: "1.00"}); err == nil || !strings.Contains(err.Error(), "商户号未配置") {
		t.Fatalf("want 原话, got %v", err)
	}
	cfg = map[string]string{"merchant_id": "m1"}
	n, err := pp.VerifyCallback(context.Background(), plugin.CallbackData{Body: fake.CallbackBody("PAY1", "10.00", true)})
	if err != nil || !n.Paid || n.OutTradeNo != "PAY1" || n.TotalAmount != "10.00" {
		t.Fatalf("callback = %+v err=%v", n, err)
	}
	if _, err := pp.VerifyCallback(context.Background(), plugin.CallbackData{Body: []byte(`{"out_trade_no":"PAY1","sign":"bad"}`)}); err == nil {
		t.Fatal("伪造回调应被拒")
	}
	q, err := pp.Query(context.Background(), "PAY1")
	if err != nil || !q.Paid {
		t.Fatalf("query = %+v err=%v", q, err)
	}
	rn, err := pp.Refund(context.Background(), plugin.RefundRequest{OutTradeNo: "PAY1", RefundNo: "R1", Amount: "1.00"})
	if err != nil || rn != "RFR1" {
		t.Fatalf("refund = %s err=%v", rn, err)
	}
	// 注册表：Replace / IsExternal / Unregister；内置名不能被顶掉
	if !plugin.Replace(p) || !plugin.IsExternal("fakepay") {
		t.Fatal("replace/register failed")
	}
	if plugin.Unregister("fakepay") != true || plugin.IsExternal("fakepay") {
		t.Fatal("unregister failed")
	}
}

func TestManifestValidate(t *testing.T) {
	bad := []Manifest{
		{Contract: 2, Name: "a_b", Type: plugin.TypePayment, Title: "t", Version: "1"},
		{Contract: 1, Name: "Bad-Name", Type: plugin.TypePayment, Title: "t", Version: "1"},
		{Contract: 1, Name: "ok_name", Type: plugin.TypeAddon, Title: "t", Version: "1"},
		{Contract: 1, Name: "ok_name", Type: plugin.TypePayment, Title: "", Version: "1"},
		{Contract: 1, Name: "ok_name", Type: plugin.TypePayment, Title: "t", Version: "1", Timeouts: map[string]int{"x": 999}},
	}
	for i, m := range bad {
		if err := m.Validate(); err == nil {
			t.Errorf("case %d should fail: %+v", i, m)
		}
	}
	if _, err := ValidateBaseURL("http://10.0.0.5:9000/", false); err == nil {
		t.Error("生产环境非本机 http 应拒绝")
	}
	if _, err := ValidateBaseURL("http://127.0.0.1:9000/", false); err != nil {
		t.Errorf("本机回环 http 应放行: %v", err)
	}
	if u, err := ValidateBaseURL("https://p.example.com/hooks/", false); err != nil || u != "https://p.example.com/hooks" {
		t.Errorf("got %q %v", u, err)
	}
}
