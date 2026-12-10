package plugin

import "testing"

func TestSceneFromUA(t *testing.T) {
	cases := []struct{ name, ua, want string }{
		{"电脑 Chrome", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36", ScenePC},
		{"Mac Safari", "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 Version/17.0 Safari/605.1.15", ScenePC},
		{"iPhone Safari", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1", SceneMobile},
		{"安卓 Chrome", "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36", SceneMobile},
		{"鸿蒙", "Mozilla/5.0 (Phone; OpenHarmony 4.0) AppleWebKit/537.36 Chrome/114.0 Safari/537.36 ArkWeb/4.1.6.1 Mobile HuaweiBrowser/5.0", SceneMobile},
		{"微信 iOS", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 MicroMessenger/8.0.47(0x18002f2f) NetType/WIFI Language/zh_CN", SceneWechat},
		{"微信安卓", "Mozilla/5.0 (Linux; Android 14; V2309A) AppleWebKit/537.36 Chrome/111.0 XWEB/1110017 MMWEBSDK/20231202 Mobile Safari/537.36 MMWEBID/1234 MicroMessenger/8.0.44.2502(0x28002C51) WeChat/arm64 Weixin NetType/WIFI Language/zh_CN ABI/arm64", SceneWechat},
		{"微信电脑版", "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 Chrome/81.0 Safari/537.36 NetType/WIFI MicroMessenger/7.0.20.1781(0x6700143B) WindowsWechat(0x63090a13) XWEB/9129", SceneWechat},
		{"企业微信按普通手机浏览器算", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 wxwork/4.1.16 MicroMessenger/7.0.1 Language/zh", SceneMobile},
		{"支付宝 App", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 ChannelId(1) Ariver/1.1.0 AliApp(AP/10.5.80.6000) Nebula WK RVKType(0) AlipayDefined(nt:WIFI,ws:390|780|3.0) AlipayClient/10.5.80.6000 Language/zh-Hans Region/CN", SceneAlipay},
		{"空 UA", "", ScenePC},
	}
	for _, c := range cases {
		if got := SceneFromUA(c.ua); got != c.want {
			t.Errorf("%s: 得到 %s，应为 %s", c.name, got, c.want)
		}
	}
}

func TestResolveScene_FrontendWins(t *testing.T) {
	const wx = "Mozilla/5.0 (iPhone) MicroMessenger/8.0"
	if got := ResolveScene("PC", wx); got != ScenePC {
		t.Fatalf("前端带的 scene 优先（大小写不敏感），得到 %s", got)
	}
	if got := ResolveScene("tablet", wx); got != SceneWechat {
		t.Fatalf("不认识的 scene 按 UA 兜底，得到 %s", got)
	}
	if got := ResolveScene("", ""); got != ScenePC {
		t.Fatalf("什么都没有按电脑算，得到 %s", got)
	}
}

func TestPickProduct(t *testing.T) {
	prefs := []string{"jsapi", "native"} // 微信里：JSAPI 优先，挑不到退回扫码
	if got := PickProduct(prefs, map[string]bool{"native": true, "jsapi": true}); got != "jsapi" {
		t.Fatalf("得到 %s", got)
	}
	if got := PickProduct(prefs, map[string]bool{"native": true, "h5": true}); got != "native" {
		t.Fatalf("H5 在微信里用不了，应退回扫码，得到 %s", got)
	}
	if got := PickProduct(prefs, map[string]bool{"h5": true}); got != "" {
		t.Fatalf("一个能用的都没有应返回空，得到 %s", got)
	}
}

func TestSwitchOn(t *testing.T) {
	cfg := map[string]string{"a": "1", "b": "0", "c": "true", "d": "", "e": " ON ", "f": "no"}
	for k, want := range map[string]bool{"a": true, "b": false, "c": true, "d": false, "e": true, "f": false} {
		if got := SwitchOn(cfg, k, !want); got != want {
			t.Errorf("%s=%q: 得到 %v", k, cfg[k], got)
		}
	}
	if !SwitchOn(cfg, "missing", true) || SwitchOn(cfg, "missing", false) {
		t.Error("键不存在时用默认值")
	}
}

func TestPresentation_ExplicitMode(t *testing.T) {
	cases := []struct {
		name     string
		r        PaymentResult
		wantMode string
		wantQR   string
	}{
		// 当面付：pay_url 填 https://qr.alipay.com/…（老前端还能跳），但新前端要画码
		{"当面付显式 qrcode", PaymentResult{Mode: PayModeQRCode, PayURL: "https://qr.alipay.com/bax01", QRContent: "https://qr.alipay.com/bax01"}, PayModeQRCode, "https://qr.alipay.com/bax01"},
		{"qrcode 没给 QRContent 用 PayURL", PaymentResult{Mode: PayModeQRCode, PayURL: "https://qr.alipay.com/bax02"}, PayModeQRCode, "https://qr.alipay.com/bax02"},
		{"jsapi 不带二维码", PaymentResult{Mode: PayModeJSAPI, QRContent: "x", JSAPIParams: map[string]string{"package": "prepay_id=1"}}, PayModeJSAPI, ""},
		{"oauth 不带二维码", PaymentResult{Mode: PayModeOAuth, PayURL: "https://open.weixin.qq.com/connect/oauth2/authorize?x"}, PayModeOAuth, ""},
		{"没填 Mode 照旧按形状推", PaymentResult{PayURL: "weixin://wxpay/bizpayurl?pr=1"}, PayModeQRCode, "weixin://wxpay/bizpayurl?pr=1"},
	}
	for _, c := range cases {
		r := c.r
		mode, qr := r.Presentation()
		if mode != c.wantMode || qr != c.wantQR {
			t.Errorf("%s: 得到 (%q, %q)，应为 (%q, %q)", c.name, mode, qr, c.wantMode, c.wantQR)
		}
	}
}

func TestPlanKeys_PayerIsDigest(t *testing.T) {
	var nilPlan *PaymentPlan
	if p, k := nilPlan.Keys(); p != "" || k != "" {
		t.Fatal("nil 计划应返回空")
	}
	p, k := (&PaymentPlan{Product: "jsapi", Payer: "oUpF8uMuAJO_M2pxb1Q9zNjWeS6o"}).Keys()
	if p != "jsapi" || len(k) != 16 || k == "oUpF8uMuAJO_M2pxb1Q9zNjWeS6o" {
		t.Fatalf("付款人只存 16 位摘要：%q %q", p, k)
	}
	if _, k2 := (&PaymentPlan{Product: "jsapi", Payer: "oUpF8uMuAJO_M2pxb1Q9zNjWeS6o"}).Keys(); k2 != k {
		t.Fatal("同一付款人摘要应稳定")
	}
	if _, k3 := (&PaymentPlan{Product: "native"}).Keys(); k3 != "" {
		t.Fatal("没有付款人时摘要为空")
	}
}
