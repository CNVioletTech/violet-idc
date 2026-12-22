package payment

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"Printf/backend_template/pkg/plugin"
)

// 需求表 #4：很多站长签不下电脑网站支付，只有当面付。勾了当面付后，
// 电脑（没勾电脑网站支付时）、微信里优先出本站页面里的支付宝付款码。
func TestAlipayPrecreate_SceneTable(t *testing.T) {
	cases := []struct {
		name   string
		cfg    map[string]string
		scene  string
		expect string
	}{
		{"只签了当面付·电脑", map[string]string{"product_page": "0", "product_precreate": "1"}, plugin.ScenePC, alipayPrecreate},
		{"只签了当面付·手机", map[string]string{"product_page": "0", "product_precreate": "1"}, plugin.SceneMobile, alipayPrecreate},
		{"只签了当面付·支付宝里", map[string]string{"product_page": "0", "product_precreate": "1"}, plugin.SceneAlipay, alipayPrecreate},
		{"只签了当面付·微信里", map[string]string{"product_page": "0", "product_precreate": "1"}, plugin.SceneWechat, alipayPrecreate},
		{"两样都签·电脑走网页支付", map[string]string{"product_precreate": "1"}, plugin.ScenePC, alipayPage},
		{"两样都签·微信里出付款码", map[string]string{"product_precreate": "1"}, plugin.SceneWechat, alipayPrecreate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			usePluginConfig(t, "alipay", c.cfg)
			plan, err := alipayPlugin{}.PlanPayment(context.Background(), plugin.PaymentRequest{Scene: c.scene})
			if err != nil {
				t.Fatal(err)
			}
			if plan.Product != c.expect || plan.Legacy != (c.expect == alipayPage) || plan.Fresh != (c.expect == alipayPrecreate) {
				t.Fatalf("得到 %+v，应为 %s（当面付同一单号不能重复申请二维码，要标 Fresh）", plan, c.expect)
			}
		})
	}
}

// 当面付下单：参数、签名、返回解析全过一遍模拟网关；回调、查单、退款与电脑网站支付共用同一套。
func TestAlipayPrecreate_CreateNotifyQueryRefund(t *testing.T) {
	gw := newFakeAlipay(t)
	usePluginConfig(t, "alipay", gw.pluginConfig(map[string]string{"product_page": "0", "product_precreate": "1"}))
	const qr = "https://qr.alipay.com/bax08888tgv7cjvlzbpd0049"
	gw.on("alipay.trade.precreate", func(biz map[string]any, _ url.Values) map[string]any {
		return map[string]any{"code": "10000", "msg": "Success", "out_trade_no": biz["out_trade_no"], "qr_code": qr}
	})

	res, err := alipayPlugin{}.CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject: "账户充值 RCG-PRE-1", OutTradeNo: "RCG-PRE-1", Amount: "100", Currency: "CNY", BaseAmount: "100",
		NotifyURL: "https://ignored.example.com/notify", Scene: plugin.ScenePC,
	})
	if err != nil {
		t.Fatal(err)
	}
	if mode, content := res.Presentation(); mode != plugin.PayModeQRCode || content != qr {
		t.Fatalf("当面付应在页面里画码：(%q, %q)", mode, content)
	}
	if res.Product != alipayPrecreate || res.ChargedAmount != "100.00" || res.ChargedCurrency != "CNY" {
		t.Fatalf("结果：%+v", res)
	}
	calls := gw.calls("alipay.trade.precreate")
	if len(calls) != 1 {
		t.Fatalf("应调一次 precreate，实际 %d 次", len(calls))
	}
	form := calls[0]
	if form.Get("notify_url") != "https://idc.example.com/api/v1/payments/alipay/notify" {
		t.Errorf("notify_url 应取插件配置：%s", form.Get("notify_url"))
	}
	if form.Get("app_id") != "2021000000000001" || form.Get("charset") != "utf-8" || form.Get("version") != "1.0" {
		t.Errorf("公共参数不对：%v", form)
	}
	biz := bizOf(t, form)
	for k, v := range map[string]string{"out_trade_no": "RCG-PRE-1", "total_amount": "100.00",
		"subject": "账户充值 RCG-PRE-1", "product_code": "FACE_TO_FACE_PAYMENT",
		// 码的有效期定死成 plugin.FreshCodeTTL：订单服务在这之内同一订单再点回同一张码，过了才申请新码、关旧码
		"timeout_express": "120m"} {
		if biz[k] != v {
			t.Errorf("biz_content.%s=%v，应为 %q", k, biz[k], v)
		}
	}

	// 回调：当面付的异步通知与网页支付同一格式、同一验签
	n, err := alipayPlugin{}.VerifyCallback(context.Background(), plugin.CallbackData{Form: gw.notifyForm(map[string]string{
		"notify_type": "trade_status_sync", "notify_id": "ac05099524730693a8b330c5ecf72da9786", "app_id": "2021000000000001",
		"charset": "utf-8", "version": "1.0", "trade_no": "2026120522001400001", "out_trade_no": "RCG-PRE-1",
		"trade_status": "TRADE_SUCCESS", "total_amount": "100.00", "seller_id": "2088101106499364", "buyer_id": "2088102122524333",
		"gmt_payment": "2026-12-05 10:00:00",
	})})
	if err != nil {
		t.Fatalf("当面付回调验签失败: %v", err)
	}
	if !n.Paid || n.OutTradeNo != "RCG-PRE-1" || n.GatewayTradeNo != "2026120522001400001" || n.TotalAmount != "100.00" {
		t.Fatalf("回调解析：%+v", n)
	}
	forged := gw.notifyForm(map[string]string{"app_id": "2021000000000001", "out_trade_no": "RCG-PRE-1", "trade_status": "TRADE_SUCCESS", "total_amount": "100.00"})
	forged["total_amount"] = []string{"0.01"}
	if _, err := (alipayPlugin{}).VerifyCallback(context.Background(), plugin.CallbackData{Form: forged}); err == nil {
		t.Fatal("篡改金额的回调应验签失败")
	}

	// 查单、退款：按 out_trade_no，和网页支付是同一个接口
	gw.on("alipay.trade.query", func(biz map[string]any, _ url.Values) map[string]any {
		return map[string]any{"code": "10000", "msg": "Success", "out_trade_no": biz["out_trade_no"], "trade_no": "2026120522001400001",
			"trade_status": "TRADE_SUCCESS", "total_amount": "100.00"}
	})
	q, err := alipayPlugin{}.Query(context.Background(), "RCG-PRE-1")
	if err != nil || !q.Paid || q.TotalAmount != "100.00" || q.GatewayTradeNo != "2026120522001400001" {
		t.Fatalf("查单：%+v %v", q, err)
	}
	gw.on("alipay.trade.refund", func(biz map[string]any, _ url.Values) map[string]any {
		if biz["out_trade_no"] != "RCG-PRE-1" || biz["refund_amount"] != "30.00" || biz["out_request_no"] != "RF-1" {
			return map[string]any{"code": "40004", "msg": "Business Failed", "sub_code": "ACQ.INVALID_PARAMETER", "sub_msg": "参数不对"}
		}
		return map[string]any{"code": "10000", "msg": "Success", "trade_no": "2026120522001400001", "out_trade_no": "RCG-PRE-1",
			"refund_fee": "30.00", "fund_change": "Y"}
	})
	rno, err := alipayPlugin{}.Refund(context.Background(), plugin.RefundRequest{OutTradeNo: "RCG-PRE-1", RefundNo: "RF-1", Amount: "30.00", TotalAmount: "100.00"})
	if err != nil || rno != "2026120522001400001" {
		t.Fatalf("退款：%q %v", rno, err)
	}
}

// 没签约当面付就勾上：支付宝回 ACQ.ACCESS_FORBIDDEN，原话要带出来给站长看。
func TestAlipayPrecreate_Rejected(t *testing.T) {
	gw := newFakeAlipay(t)
	usePluginConfig(t, "alipay", gw.pluginConfig(map[string]string{"product_page": "0", "product_precreate": "1"}))
	gw.on("alipay.trade.precreate", func(map[string]any, url.Values) map[string]any {
		return map[string]any{"code": "40004", "msg": "Business Failed", "sub_code": "ACQ.ACCESS_FORBIDDEN", "sub_msg": "交易无权限"}
	})
	_, err := alipayPlugin{}.CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject: "订单支付 X", OutTradeNo: "PAY-PRE-2", Amount: "1", Currency: "CNY", BaseAmount: "1", Scene: plugin.ScenePC,
	})
	if err == nil || !strings.Contains(err.Error(), "ACQ.ACCESS_FORBIDDEN") {
		t.Fatalf("应带出支付宝的原话，得到 %v", err)
	}
}

// 模拟网关真的在验签：插件填错了「支付宝公钥」就验不过应答，填错了应用私钥支付宝就拒请求——
// 两种都不能当下单成功。
func TestAlipayPrecreate_SignaturesChecked(t *testing.T) {
	gw := newFakeAlipay(t)
	gw.on("alipay.trade.precreate", func(biz map[string]any, _ url.Values) map[string]any {
		return map[string]any{"code": "10000", "msg": "Success", "out_trade_no": biz["out_trade_no"], "qr_code": "https://qr.alipay.com/x"}
	})
	other := newFakeAlipay(t) // 只借它的另一套密钥
	setAlipayTransport(t, gw) // 请求仍发给 gw

	wrongAliPub := gw.pluginConfig(map[string]string{"product_page": "0", "product_precreate": "1"})
	wrongAliPub["alipay_public_key"] = other.pluginConfig(nil)["alipay_public_key"]
	usePluginConfig(t, "alipay", wrongAliPub)
	if _, err := (alipayPlugin{}).CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject: "s", OutTradeNo: "PAY-SIG-1", Amount: "1", Currency: "CNY", BaseAmount: "1", Scene: plugin.ScenePC,
	}); err == nil {
		t.Fatal("支付宝公钥不对时应答验签必须失败")
	}

	wrongAppKey := gw.pluginConfig(map[string]string{"product_page": "0", "product_precreate": "1"})
	wrongAppKey["private_key"] = other.pluginConfig(nil)["private_key"]
	usePluginConfig(t, "alipay", wrongAppKey)
	_, err := alipayPlugin{}.CreatePayment(context.Background(), plugin.PaymentRequest{
		Subject: "s", OutTradeNo: "PAY-SIG-2", Amount: "1", Currency: "CNY", BaseAmount: "1", Scene: plugin.ScenePC,
	})
	if err == nil || !strings.Contains(err.Error(), "40002") {
		t.Fatalf("应用私钥不对时支付宝应拒绝（40002 验签出错），得到 %v", err)
	}
}

// 产品码按后台「扫码收款签的是」走：以前签的当面付 FACE_TO_FACE_PAYMENT（默认），2024 年起新签的订单码支付 QR_CODE_OFFLINE。
func TestAlipayPrecreate_ProductCode(t *testing.T) {
	gw := newFakeAlipay(t)
	gw.on("alipay.trade.precreate", func(biz map[string]any, _ url.Values) map[string]any {
		return map[string]any{"code": "10000", "msg": "Success", "out_trade_no": biz["out_trade_no"], "qr_code": "https://qr.alipay.com/y"}
	})
	m := alipayPlugin{}.Manifest()
	found := false
	for _, f := range m.ConfigSchema {
		if f.Key != "precreate_product_code" {
			continue
		}
		found = true
		if f.Type != plugin.FieldSelect || f.Default != "FACE_TO_FACE_PAYMENT" || len(f.Options) != 2 {
			t.Fatalf("表单字段不对：%+v", f)
		}
		// 前端回报：选中后框里放不下长文字。选项只写产品名（不超过 6 个字），产品码和怎么选放帮助文字
		for _, o := range f.Options {
			if n := utf8.RuneCountInString(o.Label); n > 6 || strings.ContainsAny(o.Label, "（(_") {
				t.Errorf("选项文字太长或带了产品码：%q（%d 字）", o.Label, n)
			}
		}
		if f.Options[0].Label != "当面付" || f.Options[1].Label != "订单码支付" {
			t.Errorf("选项：%+v", f.Options)
		}
		for _, want := range []string{"FACE_TO_FACE_PAYMENT", "QR_CODE_OFFLINE", "2024"} {
			if !strings.Contains(f.Help, want) {
				t.Errorf("帮助文字应写明 %s：%s", want, f.Help)
			}
		}
	}
	if !found {
		t.Fatal("表单里没有「扫码收款签的是」")
	}
	for i, c := range []struct{ cfg, want string }{{"", "FACE_TO_FACE_PAYMENT"}, {"QR_CODE_OFFLINE", "QR_CODE_OFFLINE"}, {"乱填", "FACE_TO_FACE_PAYMENT"}} {
		cfg := gw.pluginConfig(map[string]string{"product_page": "0", "product_precreate": "1"})
		if c.cfg != "" {
			cfg["precreate_product_code"] = c.cfg
		}
		usePluginConfig(t, "alipay", cfg)
		if _, err := (alipayPlugin{}).CreatePayment(context.Background(), plugin.PaymentRequest{
			Subject: "s", OutTradeNo: "PAY-PC-" + string(rune('A'+i)), Amount: "1", Currency: "CNY", BaseAmount: "1", Scene: plugin.ScenePC,
		}); err != nil {
			t.Fatal(err)
		}
		calls := gw.calls("alipay.trade.precreate")
		if got := bizOf(t, calls[len(calls)-1])["product_code"]; got != c.want {
			t.Errorf("配置 %q：product_code=%v，应为 %s", c.cfg, got, c.want)
		}
	}
}

// 查单时支付宝回「交易不存在」（客户没打开过付款页 / 没扫码）：要能和别的查单失败分开——
// 换渠道时它可以放心关，别的失败（网络、配置坏了）不让换（2.6.3.1 A1）。
func TestAlipayQuery_TradeNotExist(t *testing.T) {
	gw := newFakeAlipay(t)
	usePluginConfig(t, "alipay", gw.pluginConfig(nil))
	gw.on("alipay.trade.query", func(map[string]any, url.Values) map[string]any {
		return map[string]any{"code": "40004", "msg": "Business Failed", "sub_code": "ACQ.TRADE_NOT_EXIST", "sub_msg": "交易不存在"}
	})
	if _, err := (alipayPlugin{}).Query(context.Background(), "PAY-NX-1"); !errors.Is(err, plugin.ErrTradeNotExist) {
		t.Fatalf("交易不存在应认得出来（plugin.ErrTradeNotExist），得到 %v", err)
	}
	gw.on("alipay.trade.query", func(map[string]any, url.Values) map[string]any {
		return map[string]any{"code": "40004", "msg": "Business Failed", "sub_code": "ACQ.SYSTEM_ERROR", "sub_msg": "系统错误"}
	})
	if _, err := (alipayPlugin{}).Query(context.Background(), "PAY-NX-2"); err == nil || errors.Is(err, plugin.ErrTradeNotExist) {
		t.Fatalf("别的查单失败不能当成交易不存在，得到 %v", err)
	}
}
