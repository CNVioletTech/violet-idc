package payment

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

// 需求表 #4：手机浏览器、支付宝里优先手机网站支付；电脑上不用它（电脑没有支付宝 App 可拉）。
func TestAlipayWap_SceneTable(t *testing.T) {
	cases := []struct {
		name   string
		cfg    map[string]string
		scene  string
		expect string // 空 = 这个场景没有能用的
	}{
		{"三样都签·手机走手机网站支付", map[string]string{"product_wap": "1", "product_precreate": "1"}, plugin.SceneMobile, alipayWap},
		{"三样都签·支付宝里走手机网站支付", map[string]string{"product_wap": "1", "product_precreate": "1"}, plugin.SceneAlipay, alipayWap},
		{"三样都签·电脑走电脑网站支付", map[string]string{"product_wap": "1", "product_precreate": "1"}, plugin.ScenePC, alipayPage},
		{"三样都签·微信里出付款码", map[string]string{"product_wap": "1", "product_precreate": "1"}, plugin.SceneWechat, alipayPrecreate},
		{"只签手机网站支付·微信里挑到它（新前端回 open_in_browser，见 TestAlipay_InWechatOpenInBrowser）", map[string]string{"product_page": "0", "product_wap": "1"}, plugin.SceneWechat, alipayWap},
		{"只签手机网站支付·电脑上没有能用的", map[string]string{"product_page": "0", "product_wap": "1"}, plugin.ScenePC, ""},
		{"手机网站 + 当面付·电脑退回扫码", map[string]string{"product_page": "0", "product_wap": "1", "product_precreate": "1"}, plugin.ScenePC, alipayPrecreate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			usePluginConfig(t, "alipay", c.cfg)
			plan, err := alipayPlugin{}.PlanPayment(context.Background(), plugin.PaymentRequest{Scene: c.scene})
			if c.expect == "" {
				if err == nil {
					t.Fatalf("应报这个场景没有能用的产品，得到 %+v", plan)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if plan.Product != c.expect {
				t.Fatalf("得到 %s，应为 %s", plan.Product, c.expect)
			}
		})
	}
}

// 手机网站支付：拼出来的跳转地址逐项核对（网关、方法、产品码、quit_url、回调 / 回跳地址、签名）。
func TestAlipayWap_URL(t *testing.T) {
	gw := newFakeAlipay(t) // 只借它的密钥；wap.pay 是拼地址，不发请求
	usePluginConfig(t, "alipay", gw.pluginConfig(map[string]string{"product_page": "0", "product_wap": "1"}))
	res, err := alipayPlugin{}.CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject: "订单支付 ORD-WAP-1", OutTradeNo: "PAY-WAP-1", Amount: "66.6", Currency: "CNY", BaseAmount: "66.6",
		Scene: plugin.SceneMobile, ReturnURL: "https://idc.example.com/console/pay/ORD-WAP-1/result",
		PageURL: "https://idc.example.com/console/pay/ORD-WAP-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if mode, _ := res.Presentation(); mode != plugin.PayModeRedirect || res.Product != alipayWap {
		t.Fatalf("手机网站支付应整页跳：mode=%s product=%s", mode, res.Product)
	}
	if len(gw.calls("alipay.trade.wap.pay")) != 0 {
		t.Fatal("wap.pay 只拼地址，不该从服务端发请求")
	}
	u, err := url.Parse(res.PayURL)
	if err != nil || u.Host != "openapi.alipay.com" || u.Path != "/gateway.do" {
		t.Fatalf("网关不对：%s", res.PayURL)
	}
	q := u.Query()
	for k, v := range map[string]string{
		"method": "alipay.trade.wap.pay", "app_id": "2021000000000001", "sign_type": "RSA2", "charset": "utf-8",
		"notify_url": "https://idc.example.com/api/v1/payments/alipay/notify",
		"return_url": "https://idc.example.com/console/pay/ORD-WAP-1/result",
	} {
		if q.Get(k) != v {
			t.Errorf("%s=%q，应为 %q", k, q.Get(k), v)
		}
	}
	biz := bizOf(t, q)
	for k, v := range map[string]string{"product_code": "QUICK_WAP_WAY", "out_trade_no": "PAY-WAP-1", "total_amount": "66.60",
		"subject": "订单支付 ORD-WAP-1", "quit_url": "https://idc.example.com/console/pay/ORD-WAP-1"} {
		if biz[k] != v {
			t.Errorf("biz_content.%s=%v，应为 %q", k, biz[k], v)
		}
	}
	sig, _ := base64.StdEncoding.DecodeString(q.Get("sign"))
	d := sha256.Sum256([]byte(signString(q, "sign")))
	if err := rsa.VerifyPKCS1v15(&gw.appKey.PublicKey, crypto.SHA256, d[:], sig); err != nil {
		t.Fatalf("按支付宝规则验签失败: %v", err)
	}

	// 没有发起页时 quit_url 退到同步跳转地址
	res, err = alipayPlugin{}.CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject: "s", OutTradeNo: "PAY-WAP-2", Amount: "1", Currency: "CNY", BaseAmount: "1",
		Scene: plugin.SceneMobile, ReturnURL: "https://idc.example.com/console/billing/recharge",
	})
	if err != nil {
		t.Fatal(err)
	}
	u, _ = url.Parse(res.PayURL)
	if got := bizOf(t, u.Query())["quit_url"]; got != "https://idc.example.com/console/billing/recharge" {
		t.Fatalf("quit_url=%v", got)
	}
}

// 手机网站支付的异步通知与其它产品同一格式：验签、解析一致。
func TestAlipayWap_Notify(t *testing.T) {
	gw := newFakeAlipay(t)
	usePluginConfig(t, "alipay", gw.pluginConfig(map[string]string{"product_wap": "1"}))
	n, err := alipayPlugin{}.VerifyCallback(context.Background(), plugin.CallbackData{Form: gw.notifyForm(map[string]string{
		"notify_type": "trade_status_sync", "app_id": "2021000000000001", "trade_no": "2026120522001400002",
		"out_trade_no": "PAY-WAP-1", "trade_status": "TRADE_SUCCESS", "total_amount": "66.60", "seller_id": "2088101106499364",
	})})
	if err != nil || !n.Paid || n.TotalAmount != "66.60" || n.OutTradeNo != "PAY-WAP-1" {
		t.Fatalf("回调：%+v %v", n, err)
	}
}

// 前端回报（需求表 #4）：微信里挑到支付宝跳转类产品时，后端以前照样建支付单、给跳转地址，前端拿到才发现
// 被微信拦、改成提示「在浏览器打开」——每拦一次留一张待支付单。现在计划里直接标 OpenInBrowser，
// 调用方不建单；勾了当面付的照旧出码。只对带了 page_url 的新前端这样做（老前端不认识这个 pay_mode）。
func TestAlipay_InWechatOpenInBrowser(t *testing.T) {
	const page = "https://idc.example.com/console/billing/recharge?amount=100&method=alipay"
	cases := []struct {
		name        string
		cfg         map[string]string
		scene, page string
		product     string
		openIn      bool
	}{
		{"默认（只签电脑网站支付）·微信里·新前端", map[string]string{}, plugin.SceneWechat, page, alipayPage, true},
		{"只签手机网站支付·微信里·新前端", map[string]string{"product_page": "0", "product_wap": "1"}, plugin.SceneWechat, page, alipayWap, true},
		{"勾了当面付·微信里照旧出码", map[string]string{"product_precreate": "1"}, plugin.SceneWechat, page, alipayPrecreate, false},
		{"默认·微信里·老前端没带 page_url，照旧给跳转", map[string]string{}, plugin.SceneWechat, "", alipayPage, false},
		{"默认·手机浏览器不受影响", map[string]string{}, plugin.SceneMobile, page, alipayPage, false},
		{"手机网站支付·支付宝里不受影响", map[string]string{"product_wap": "1"}, plugin.SceneAlipay, page, alipayWap, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			usePluginConfig(t, "alipay", c.cfg)
			plan, err := alipayPlugin{}.PlanPayment(context.Background(), plugin.PaymentRequest{Scene: c.scene, PageURL: c.page})
			if err != nil {
				t.Fatal(err)
			}
			if plan.Product != c.product || (plan.OpenInBrowser != "") != c.openIn {
				t.Fatalf("得到 %+v，应为 %s（在浏览器打开=%v）", plan, c.product, c.openIn)
			}
			if c.openIn && !strings.Contains(plan.OpenInBrowser, "在浏览器打开") {
				t.Fatalf("提示要告诉客户怎么做：%q", plan.OpenInBrowser)
			}
		})
	}
}
