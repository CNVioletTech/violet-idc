package plugin

import "testing"

// 需求表 #1：前端拿 pay_url 一律整页跳转，微信 Native 的 weixin:// 码串跳过去付不了。
// 展示方式由后端按结果形状推出来，前端照 pay_mode 做。
func TestPaymentResultPresentation(t *testing.T) {
	const code = "weixin://wxpay/bizpayurl?pr=AbCdEf1"
	cases := []struct {
		name     string
		res      *PaymentResult
		mode, qr string
	}{
		{"微信 Native：pay_url 与 qr_content 都是 weixin:// 码串", &PaymentResult{PayURL: code, QRContent: code}, PayModeQRCode, code},
		{"只给了 weixin:// 的 pay_url（老写法）", &PaymentResult{PayURL: code}, PayModeQRCode, code},
		{"只给了二维码内容（当面付这类）", &PaymentResult{QRContent: "https://qr.alipay.com/bax01"}, PayModeQRCode, "https://qr.alipay.com/bax01"},
		{"支付宝电脑网站支付：https 跳转", &PaymentResult{PayURL: "https://openapi.alipay.com/gateway.do?x=1", QRContent: "https://openapi.alipay.com/gateway.do?x=1"}, PayModeRedirect, ""},
		{"易支付收银台", &PaymentResult{PayURL: "https://pay.example.com/submit.php?a=1"}, PayModeRedirect, ""},
		{"USDT：线下 + 地址二维码", &PaymentResult{PayURL: "TXyz", QRContent: "TXyz", Instructions: "转账", Manual: true}, PayModeManual, "TXyz"},
		{"对公转账：只有指引", &PaymentResult{Instructions: "账户…", Manual: true}, PayModeManual, ""},
		{"什么都没有", &PaymentResult{}, "", ""},
		{"nil", nil, "", ""},
	}
	for _, c := range cases {
		mode, qr := c.res.Presentation()
		if mode != c.mode || qr != c.qr {
			t.Errorf("%s: got (%q, %q) want (%q, %q)", c.name, mode, qr, c.mode, c.qr)
		}
	}
}
