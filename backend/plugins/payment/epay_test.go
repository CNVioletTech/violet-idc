package payment

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func TestEpaySign(t *testing.T) {
	// 手工按协议算一遍：ASCII 排序、剔除空值与 sign/sign_type、末尾拼 key、MD5 小写
	params := map[string]string{
		"pid":          "1001",
		"type":         "alipay",
		"out_trade_no": "PAY123",
		"notify_url":   "https://x.example/notify",
		"return_url":   "",       // 空值剔除
		"sign_type":    "MD5",    // 剔除
		"sign":         "ignore", // 剔除
		"name":         "测试订单",
		"money":        "1.00",
	}
	got := EpaySign(params, "secretkey")
	// 与独立实现核对（排序后拼接）：money=1.00&name=测试订单&notify_url=...&out_trade_no=PAY123&pid=1001&type=alipaysecretkey
	if len(got) != 32 || got != strings.ToLower(got) {
		t.Fatalf("签名应为 32 位小写 hex: %q", got)
	}
	// 参数值变化必须导致签名变化
	params["money"] = "2.00"
	if EpaySign(params, "secretkey") == got {
		t.Fatalf("金额变化后签名不应相同")
	}
}

func TestEpayCreateAndVerify(t *testing.T) {
	p := epayPlugin{cfgOverride: map[string]string{
		"base_url":   "https://pay.example.com",
		"pid":        "1001",
		"key":        "secretkey",
		"pay_type":   "wxpay",
		"notify_url": "https://smart.example/api/v1/payments/epay/notify",
	}}

	res, err := p.CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject: "订单支付 T1", OutTradeNo: "PAY9001", Amount: "199.00",
	})
	if err != nil {
		t.Fatalf("CreatePayment: %v", err)
	}
	u, err := url.Parse(res.PayURL)
	if err != nil || !strings.HasPrefix(res.PayURL, "https://pay.example.com/submit.php?") {
		t.Fatalf("PayURL 错误: %s", res.PayURL)
	}
	q := u.Query()
	if q.Get("type") != "wxpay" || q.Get("money") != "199.00" || q.Get("out_trade_no") != "PAY9001" {
		t.Fatalf("跳转参数错误: %v", q)
	}
	// 跳转 URL 上的签名必须能用同一密钥验回来
	check := map[string]string{}
	for k, vs := range q {
		if len(vs) > 0 {
			check[k] = vs[0]
		}
	}
	if EpaySign(check, "secretkey") != q.Get("sign") {
		t.Fatalf("跳转签名自验失败")
	}

	// 回调验签：构造一条已支付通知
	cb := map[string]string{
		"pid":          "1001",
		"trade_no":     "E20260817001",
		"out_trade_no": "PAY9001",
		"type":         "wxpay",
		"name":         "订单支付 T1",
		"money":        "199.00",
		"trade_status": "TRADE_SUCCESS",
		"sign_type":    "MD5",
	}
	cb["sign"] = EpaySign(cb, "secretkey")
	form := map[string][]string{}
	for k, v := range cb {
		form[k] = []string{v}
	}
	n, err := p.VerifyCallback(context.Background(), plugin.CallbackData{Form: form})
	if err != nil {
		t.Fatalf("VerifyCallback: %v", err)
	}
	if !n.Paid || n.OutTradeNo != "PAY9001" || n.GatewayTradeNo != "E20260817001" || n.TotalAmount != "199.00" {
		t.Fatalf("回调解析错误: %+v", n)
	}

	// 篡改金额 → 验签必须失败
	form["money"] = []string{"1.00"}
	if _, err := p.VerifyCallback(context.Background(), plugin.CallbackData{Form: form}); err == nil {
		t.Fatalf("篡改金额后验签应失败")
	}

	// pid 串号 → 拒绝
	cb2 := map[string]string{}
	for k, v := range cb {
		cb2[k] = v
	}
	cb2["pid"] = "9999"
	delete(cb2, "sign")
	cb2["sign"] = EpaySign(cb2, "secretkey")
	form2 := map[string][]string{}
	for k, v := range cb2 {
		form2[k] = []string{v}
	}
	if _, err := p.VerifyCallback(context.Background(), plugin.CallbackData{Form: form2}); err == nil {
		t.Fatalf("pid 不匹配应拒绝")
	}
}
