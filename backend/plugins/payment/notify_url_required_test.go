package payment

// 回调地址不再按请求的 Host 推导（cr-1210 N2）：插件配置里没填、调用方也给不出（本站域名没配）时，
// 拒绝下单并说清楚要管理员填什么——不能建一张没有回调地址的单，客户付了钱却到不了账。

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func TestEpay_RefusesWithoutNotifyURL(t *testing.T) {
	p := epayPlugin{cfgOverride: map[string]string{
		"base_url": "https://pay.example.com", "pid": "1001", "key": "secretkey", "pay_type": "alipay",
	}}
	req := plugin.PaymentRequest{Subject: "订单支付 T2", OutTradeNo: "PAY9002", Amount: "1.00"}
	if res, err := p.CreatePayment(context.Background(), req); err == nil || !strings.Contains(err.Error(), "异步回调地址") {
		t.Fatalf("没有回调地址应拒绝下单并说明原因：res=%+v err=%v", res, err)
	}
	// 调用方给了（本站域名配好了）就照常下单
	req.NotifyURL = "https://smart.example/api/v1/payments/epay/notify"
	res, err := p.CreatePayment(context.Background(), req)
	if err != nil || !strings.Contains(res.PayURL, "notify_url=https%3A%2F%2Fsmart.example%2Fapi%2Fv1%2Fpayments%2Fepay%2Fnotify") {
		t.Fatalf("调用方给了回调地址应照常下单：res=%+v err=%v", res, err)
	}
}

func TestAlipay_RefusesWithoutNotifyURL(t *testing.T) {
	f := newFakeAlipay(t)
	usePluginConfig(t, "alipay", f.pluginConfig(map[string]string{"notify_url": ""}))
	req := plugin.PaymentRequest{Subject: "订单支付 T3", OutTradeNo: "PAY9003", Amount: "1.00", Currency: "CNY", BaseAmount: "1.00",
		Scene: plugin.ScenePC}
	if res, err := (alipayPlugin{}).CreatePayment(context.Background(), req); err == nil || !strings.Contains(err.Error(), "异步回调地址") {
		t.Fatalf("没有回调地址应拒绝下单并说明原因：res=%+v err=%v", res, err)
	}
	req.NotifyURL = "https://smart.example/api/v1/payments/alipay/notify"
	res, err := (alipayPlugin{}).CreatePayment(context.Background(), req)
	if err != nil || !strings.Contains(res.PayURL, "notify_url=https%3A%2F%2Fsmart.example%2Fapi%2Fv1%2Fpayments%2Falipay%2Fnotify") {
		t.Fatalf("调用方给了回调地址应照常下单：res=%+v err=%v", res, err)
	}
}
