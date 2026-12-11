package payment_service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

// planPay 假的「分产品」支付插件：按场景挑产品，行为照着真实的微信插件来——
// 电脑 Native（升级前唯一的那种）、手机浏览器 H5（付款人 = IP）、微信里 JSAPI（先授权拿 openid）。
type planPay struct {
	name string

	mu       sync.Mutex
	plans    []plugin.PaymentRequest // PlanPayment 收到的请求
	creates  []plugin.PaymentRequest // CreatePayment 收到的请求
	failOnce map[string]bool         // 这些单号下单失败一次（模拟码过期、交易已关）
}

func (p *planPay) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypePayment, Title: "test plan"}
}
func (p *planPay) ExternalPlugin() bool { return true }

func (p *planPay) PlanPayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentPlan, error) {
	p.mu.Lock()
	p.plans = append(p.plans, req)
	p.mu.Unlock()
	switch req.Scene {
	case plugin.ScenePC:
		return &plugin.PaymentPlan{Product: "native", Legacy: true}, nil
	case plugin.SceneMobile:
		return &plugin.PaymentPlan{Product: "h5", Payer: req.ClientIP}, nil
	case plugin.SceneWechat:
		switch req.OAuthCode {
		case "EXPIRED": // 像微信回 40163：code 已经用过
			return nil, fmt.Errorf("%w：微信网页授权换 openid 失败：errcode=40163 errmsg=code been used", plugin.ErrPayAuthExpired)
		case "BADSECRET": // 像微信回 40125：站长 AppSecret 填错，重新授权也没用
			return nil, errors.New("微信网页授权换 openid 失败：errcode=40125 errmsg=invalid appsecret")
		}
		if req.OAuthCode == "" {
			return &plugin.PaymentPlan{Product: "jsapi", AuthURL: "https://open.weixin.qq.com/connect/oauth2/authorize?redirect_uri=" +
				url.QueryEscape(req.PageURL) + "#wechat_redirect"}, nil
		}
		return &plugin.PaymentPlan{Product: "jsapi", Payer: "openid-of-" + req.OAuthCode}, nil
	case plugin.SceneAlipay: // 像支付宝当面付：同一单号不能重复申请二维码
		return &plugin.PaymentPlan{Product: "precreate", Fresh: true}, nil
	}
	return nil, errors.New("测试插件：这个场景没有能用的产品")
}

func (p *planPay) CreatePayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	p.mu.Lock()
	p.creates = append(p.creates, req)
	fail := p.failOnce[req.OutTradeNo]
	delete(p.failOnce, req.OutTradeNo)
	p.mu.Unlock()
	if fail {
		return nil, errors.New("ACQ.TRADE_HAS_CLOSE 交易已经关闭")
	}
	if req.Plan == nil {
		return nil, errors.New("调用方应先出计划再下单")
	}
	switch req.Plan.Product {
	case "native":
		return &plugin.PaymentResult{PayURL: "weixin://wxpay/bizpayurl?pr=" + req.OutTradeNo, Product: "native"}, nil
	case "h5":
		return &plugin.PaymentResult{PayURL: "https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?prepay_id=" + req.OutTradeNo, Product: "h5"}, nil
	case "precreate":
		return &plugin.PaymentResult{Mode: plugin.PayModeQRCode, PayURL: "https://qr.alipay.com/" + req.OutTradeNo, Product: "precreate"}, nil
	case "jsapi":
		return &plugin.PaymentResult{Mode: plugin.PayModeJSAPI, Product: "jsapi", JSAPIParams: map[string]string{
			"appId": "wxtest", "package": "prepay_id=wx" + req.OutTradeNo, "signType": "RSA", "paySign": "sig"}}, nil
	}
	return nil, fmt.Errorf("unknown product %q", req.Plan.Product)
}
func (p *planPay) VerifyCallback(context.Context, plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("unused")
}
func (p *planPay) Refund(context.Context, plugin.RefundRequest) (string, error) {
	return "", errors.New("unused")
}

// Query 网关那边一律没付（码过期 / 交易已关）：复用的单下单失败时订单服务先查单，没付才换新单。
func (p *planPay) Query(context.Context, string) (*plugin.PaymentQueryResult, error) {
	return &plugin.PaymentQueryResult{Paid: false}, nil
}

// browserPay 假的「微信里只能跳转」渠道（像没勾当面付的支付宝）：微信里标 OpenInBrowser，别处给跳转地址。
type browserPay struct{ planPay }

func (p *browserPay) PlanPayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentPlan, error) {
	plan := &plugin.PaymentPlan{Product: "wap"}
	if req.Scene == plugin.SceneWechat && req.PageURL != "" {
		plan.OpenInBrowser = "微信里打不开支付宝付款页面。请点右上角「···」，选择「在浏览器打开」"
	}
	return plan, nil
}
func (p *browserPay) CreatePayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	return &plugin.PaymentResult{PayURL: "https://openapi.alipay.com/gateway.do?method=alipay.trade.wap.pay&out_trade_no=" + req.OutTradeNo, Product: "wap"}, nil
}

func (p *planPay) lastPlan() plugin.PaymentRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.plans[len(p.plans)-1]
}

// 需求表 #4：付款请求带设备场景，后端在勾选的产品里挑；JSAPI 先授权、不建支付单；
// 产品记进 payments.extra（不加列），订单的待支付单只在同产品、同付款人时复用。
func TestPayProducts_SceneOAuthReuse(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	withSiteDomain(t, "idc.example.com") // 回调地址按本站域名拼；测试渠道是外部插件，拼不出会拒绝下单
	ctx := context.Background()
	pool := globals.DB.Pool
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, memPluginStore{})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })

	fake := &planPay{name: "t_pp_wx", failOnce: map[string]bool{}}
	if !plugin.Replace(fake) {
		t.Fatal("register fake plugin failed")
	}
	t.Cleanup(func() { plugin.Unregister(fake.name) })
	if err := pm.SetEnabled(ctx, fake.name, true); err != nil {
		t.Fatal(err)
	}

	var userID, tenantID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("pay_product_%d", time.Now().UnixNano())).Scan(&userID); err != nil {
		t.Skipf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, 'pay product', 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, userID).Scan(&tenantID); err != nil {
		t.Skipf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM payments WHERE tenant_id = $1`,
			`DELETE FROM orders WHERE tenant_id = $1`,
			`DELETE FROM asset_accounts WHERE tenant_id = $1`,
			`DELETE FROM tenants WHERE id = $1`,
		} {
			_, _ = pool.Exec(context.Background(), q, tenantID)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	const host = "idc.example.com"
	newCtx := func(ua, ip string) *app.RequestContext {
		c := app.NewContext(1)
		c.Request.SetHost(host)
		c.Request.Header.SetUserAgentBytes([]byte(ua))
		if ip != "" {
			c.Request.Header.Set("X-Real-IP", ip)
		}
		c.Set("tenant_id", tenantID)
		c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(userID)})
		return c
	}
	countPayments := func() int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM payments WHERE tenant_id = $1`, tenantID).Scan(&n)
		return n
	}
	str := func(s string) *string { return &s }
	const iPhoneUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148"
	const wechatUA = iPhoneUA + " MicroMessenger/8.0.47(0x18002f2f) NetType/WIFI Language/zh_CN"

	// ---- 充值 ----
	t.Run("充值·微信里先授权：回 oauth、不建支付单；page_url 去掉回跳参数原样交给插件", func(t *testing.T) {
		before := countPayments()
		page := "https://" + host + "/console/billing/recharge?amount=100&code=OLD&state=smartpay"
		resp, rc := asset_service.Get().Recharge(ctx, newCtx(wechatUA, ""), &asset.RechargeReq{
			Amount: "100", PayMethod: fake.name, PageUrl: str(page)})
		if rc != code.RechargeSuccess {
			t.Fatalf("code=%d", rc)
		}
		if resp.PayMode != plugin.PayModeOAuth || resp.PaymentNo != "" || resp.PayProduct != "jsapi" {
			t.Fatalf("应回 oauth、不带支付单号：%+v", resp)
		}
		if got := fake.lastPlan(); got.Scene != plugin.SceneWechat || got.PageURL != "https://"+host+"/console/billing/recharge?amount=100" {
			t.Fatalf("没带 scene 时按 UA 认出微信、page_url 去掉 code/state：scene=%s page=%s", got.Scene, got.PageURL)
		}
		if countPayments() != before {
			t.Fatal("跳去授权这一步不该建支付单")
		}
	})

	t.Run("外站 page_url 不收", func(t *testing.T) {
		_, rc := asset_service.Get().Recharge(ctx, newCtx(wechatUA, ""), &asset.RechargeReq{
			Amount: "100", PayMethod: fake.name, PageUrl: str("https://evil.example.org/steal")})
		if rc != code.RechargeSuccess {
			t.Fatalf("code=%d", rc)
		}
		if got := fake.lastPlan(); got.PageURL != "" {
			t.Fatalf("外站地址不该交给插件当授权回跳：%q", got.PageURL)
		}
	})

	t.Run("充值·授权回来带 code：jsapi + 调起参数；extra 记产品和付款人摘要（不存 openid 原文）", func(t *testing.T) {
		resp, rc := asset_service.Get().Recharge(ctx, newCtx(wechatUA, ""), &asset.RechargeReq{
			Amount: "100", PayMethod: fake.name, Scene: str("wechat"), OauthCode: str("CODE1")})
		if rc != code.RechargeSuccess {
			t.Fatalf("code=%d", rc)
		}
		if resp.PayMode != plugin.PayModeJSAPI || resp.PayProduct != "jsapi" || resp.JsapiParams["package"] == "" || resp.PaymentNo == "" {
			t.Fatalf("应回 jsapi + 调起参数：%+v", resp)
		}
		var product, payer string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(extra->>'pay_product',''), COALESCE(extra->>'pay_payer','') FROM payments WHERE payment_no = $1`,
			resp.PaymentNo).Scan(&product, &payer); err != nil {
			t.Fatal(err)
		}
		wantProduct, wantPayer := (&plugin.PaymentPlan{Product: "jsapi", Payer: "openid-of-CODE1"}).Keys()
		if product != wantProduct || payer != wantPayer || payer == "openid-of-CODE1" {
			t.Fatalf("extra 应记 pay_product=jsapi、pay_payer=摘要：%q %q", product, payer)
		}
	})

	t.Run("充值·前端带的 scene 优先于 UA", func(t *testing.T) {
		resp, rc := asset_service.Get().Recharge(ctx, newCtx(wechatUA, ""), &asset.RechargeReq{
			Amount: "100", PayMethod: fake.name, Scene: str("pc")})
		if rc != code.RechargeSuccess || resp.PayMode != plugin.PayModeQRCode || resp.PayProduct != "native" {
			t.Fatalf("scene=pc 应走 Native 扫码：code=%d %+v", rc, resp)
		}
	})

	// ---- 订单 ----
	newOrder := func() int64 {
		var orderID int64
		if err := pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
			VALUES ($1, $2, 'new', 0, 88, 88, NOW() + interval '1 day') RETURNING id`,
			tenantID, fmt.Sprintf("PPROD%d", time.Now().UnixNano())).Scan(&orderID); err != nil {
			t.Fatalf("seed order: %v", err)
		}
		return orderID
	}
	pay := func(orderID int64, ua, ip string, scene, oauth string) *order.PayOrderResp {
		t.Helper()
		req := &order.PayOrderReq{Id: orderID, PayMethod: fake.name}
		if scene != "" {
			req.Scene = str(scene)
		}
		if oauth != "" {
			req.OauthCode = str(oauth)
		}
		resp, rc := order_service.Get().PayOrder(ctx, newCtx(ua, ip), req)
		if rc != code.OrderSuccess {
			t.Fatalf("订单支付失败 code=%d", rc)
		}
		return resp
	}
	statusOf := func(no string) int {
		var st int
		if err := pool.QueryRow(ctx, `SELECT status FROM payments WHERE payment_no = $1`, no).Scan(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}

	t.Run("订单·同产品复用、换产品新建并关掉旧单、JSAPI 换人不复用", func(t *testing.T) {
		oid := newOrder()
		r1 := pay(oid, "", "", "pc", "")
		r2 := pay(oid, "", "", "pc", "")
		if r1.PayMode != plugin.PayModeQRCode || r1.PaymentNo == "" || r2.PaymentNo != r1.PaymentNo {
			t.Fatalf("电脑上两次付同一单应复用同一张 Native 支付单：%s / %s", r1.PaymentNo, r2.PaymentNo)
		}
		r3 := pay(oid, "", "", "wechat", "")
		if r3.PayMode != plugin.PayModeOAuth || r3.PaymentNo != "" {
			t.Fatalf("微信里先授权：%+v", r3)
		}
		if statusOf(r1.PaymentNo) != 0 {
			t.Fatal("只是跳去授权，不该动已有的待支付单")
		}
		r4 := pay(oid, "", "", "wechat", "CODEA")
		if r4.PayMode != plugin.PayModeJSAPI || r4.PaymentNo == r1.PaymentNo {
			t.Fatalf("换成 JSAPI 应新建支付单：%+v", r4)
		}
		if statusOf(r1.PaymentNo) != 3 {
			t.Fatal("换产品后旧的 Native 单应关掉（任何时刻只留一个收款口子）")
		}
		r5 := pay(oid, "", "", "wechat", "CODEA2") // 换一个微信用户来付（测试插件按 code 算出不同的 openid）
		if r5.PaymentNo == r4.PaymentNo {
			t.Fatal("JSAPI 付款人不同不该复用（预支付单绑着 openid）")
		}
	})

	t.Run("订单·升级前建的待支付单（没记产品）按 Native 复用，行为不变", func(t *testing.T) {
		oid := newOrder()
		legacyNo := fmt.Sprintf("PAYLEGACY%d", time.Now().UnixNano())
		if _, err := pool.Exec(ctx, `INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, payment_gateway, related_type, related_id, status, created_at, updated_at)
			VALUES ($1, $2, 'pay', 88, $3, $3, 'order', $4, 0, NOW(), NOW())`, legacyNo, tenantID, fake.name, oid); err != nil {
			t.Fatal(err)
		}
		if r := pay(oid, "", "", "pc", ""); r.PaymentNo != legacyNo {
			t.Fatalf("老单应被复用，得到 %s", r.PaymentNo)
		}
		r := pay(oid, iPhoneUA, "203.0.113.9", "", "")
		if r.PayProduct != "h5" || r.PaymentNo == legacyNo {
			t.Fatalf("手机浏览器（按 UA 认）应走 H5 并新建支付单：%+v", r)
		}
		if got := fake.lastPlan(); got.Scene != plugin.SceneMobile {
			t.Fatalf("scene 应按 UA 认成 mobile，得到 %s", got.Scene)
		}
	})

	t.Run("订单·Fresh 产品（当面付）码有效期内再点回同一张码，不再申请新码", func(t *testing.T) {
		oid := newOrder()
		r1 := pay(oid, "", "", "alipay", "")
		r2 := pay(oid, "", "", "alipay", "")
		if r1.PayMode != plugin.PayModeQRCode || r1.PaymentNo != r2.PaymentNo || r1.QrContent != r2.QrContent {
			t.Fatalf("当面付码还有效时应回同一张：%s / %s", r1.PaymentNo, r2.PaymentNo)
		}
		if statusOf(r1.PaymentNo) != 0 {
			t.Fatalf("同一张码应仍待支付：%d", statusOf(r1.PaymentNo))
		}
	})

	t.Run("授权失效回单独的业务码 60815（充值、订单都是），站长配置错了仍是普通失败；都不建支付单", func(t *testing.T) {
		before := countPayments()
		bodyCode := func(c *app.RequestContext) float64 {
			var b map[string]any
			if err := sonic.Unmarshal(c.Response.Body(), &b); err != nil {
				t.Fatalf("应答不是 JSON：%s", c.Response.Body())
			}
			if d, _ := b["data"].(map[string]any); d == nil || !strings.Contains(fmt.Sprint(d["error"]), "errcode=") {
				t.Fatalf("data.error 应带微信原话：%s", c.Response.Body())
			}
			return b["code"].(float64)
		}
		c := newCtx(wechatUA, "")
		_, rc := asset_service.Get().Recharge(ctx, c, &asset.RechargeReq{Amount: "100", PayMethod: fake.name, Scene: str("wechat"), OauthCode: str("EXPIRED")})
		if rc != code.PaymentAuthExpired || bodyCode(c) != float64(code.PaymentAuthExpired) {
			t.Fatalf("充值：code=%d", rc)
		}
		c = newCtx(wechatUA, "")
		_, rc = asset_service.Get().Recharge(ctx, c, &asset.RechargeReq{Amount: "100", PayMethod: fake.name, Scene: str("wechat"), OauthCode: str("BADSECRET")})
		if rc != code.RechargeFailed || bodyCode(c) != float64(code.RechargeFailed) {
			t.Fatalf("配置错了应是普通充值失败：code=%d", rc)
		}
		oid := newOrder()
		c = newCtx(wechatUA, "")
		_, rc = order_service.Get().PayOrder(ctx, c, &order.PayOrderReq{Id: oid, PayMethod: fake.name, Scene: str("wechat"), OauthCode: str("EXPIRED")})
		if rc != code.PaymentAuthExpired || bodyCode(c) != float64(code.PaymentAuthExpired) {
			t.Fatalf("订单：code=%d", rc)
		}
		c = newCtx(wechatUA, "")
		_, rc = order_service.Get().PayOrder(ctx, c, &order.PayOrderReq{Id: oid, PayMethod: fake.name, Scene: str("wechat"), OauthCode: str("BADSECRET")})
		if rc != code.OrderPayFailed {
			t.Fatalf("配置错了应是普通订单支付失败：code=%d", rc)
		}
		if countPayments() != before {
			t.Fatal("换不到 openid 时不该建支付单")
		}
	})

	t.Run("微信里只能跳转的渠道：回 open_in_browser + 提示，不建支付单、不动已有待支付单；老前端照旧给跳转", func(t *testing.T) {
		bp := &browserPay{planPay{name: "t_pp_ali"}}
		if !plugin.Replace(bp) {
			t.Fatal("register browserPay failed")
		}
		t.Cleanup(func() { plugin.Unregister(bp.name) })
		if err := pm.SetEnabled(ctx, bp.name, true); err != nil {
			t.Fatal(err)
		}
		page := str("https://" + host + "/console/billing/recharge?amount=100&method=t_pp_ali")
		before := countPayments()
		resp, rc := asset_service.Get().Recharge(ctx, newCtx(wechatUA, ""), &asset.RechargeReq{Amount: "100", PayMethod: bp.name, Scene: str("wechat"), PageUrl: page})
		if rc != code.RechargeSuccess || resp.PayMode != plugin.PayModeOpenInBrowser || resp.PayUrl != "" || resp.PaymentNo != "" ||
			resp.PayProduct != "wap" || !strings.Contains(resp.Instructions, "在浏览器打开") {
			t.Fatalf("充值应回 open_in_browser + 提示、不带支付单：code=%d %+v", rc, resp)
		}
		if countPayments() != before {
			t.Fatal("被微信拦的这一下不该建支付单")
		}

		oid := newOrder()
		// 先在手机浏览器里建过一张待支付单，再到微信里点：那张单不能被关掉
		first, rc := order_service.Get().PayOrder(ctx, newCtx(iPhoneUA, ""), &order.PayOrderReq{Id: oid, PayMethod: bp.name, Scene: str("mobile"), PageUrl: page})
		if rc != code.OrderSuccess || first.PayMode != plugin.PayModeRedirect || first.PaymentNo == "" {
			t.Fatalf("手机浏览器应正常跳转：%+v", first)
		}
		before = countPayments()
		r, rc := order_service.Get().PayOrder(ctx, newCtx(wechatUA, ""), &order.PayOrderReq{Id: oid, PayMethod: bp.name, Scene: str("wechat"), PageUrl: page})
		if rc != code.OrderSuccess || r.PayMode != plugin.PayModeOpenInBrowser || r.PaymentNo != "" || r.PayUrl != "" || r.Instructions == "" {
			t.Fatalf("订单应回 open_in_browser：%+v", r)
		}
		if countPayments() != before || statusOf(first.PaymentNo) != 0 {
			t.Fatal("不该建新单，也不该关掉手机浏览器里那张待支付单")
		}

		// 老前端不带 page_url：照旧建单给跳转（它不认识 open_in_browser，空 pay_url 会被当成付清）
		old, rc := asset_service.Get().Recharge(ctx, newCtx(wechatUA, ""), &asset.RechargeReq{Amount: "100", PayMethod: bp.name})
		if rc != code.RechargeSuccess || old.PayMode != plugin.PayModeRedirect || old.PaymentNo == "" {
			t.Fatalf("老前端行为应不变：%+v", old)
		}
	})

	t.Run("订单·复用的单在网关那边下不了（码过期、交易已关）：换新单重下，旧单关掉", func(t *testing.T) {
		oid := newOrder()
		r1 := pay(oid, "", "", "pc", "")
		fake.mu.Lock()
		fake.failOnce[r1.PaymentNo] = true
		fake.mu.Unlock()
		r2 := pay(oid, "", "", "pc", "")
		if r2.PaymentNo == r1.PaymentNo || r2.PayMode != plugin.PayModeQRCode {
			t.Fatalf("应换新单：%s → %+v", r1.PaymentNo, r2)
		}
		if statusOf(r1.PaymentNo) != 3 || statusOf(r2.PaymentNo) != 0 {
			t.Fatalf("旧单应关、新单待支付：%d %d", statusOf(r1.PaymentNo), statusOf(r2.PaymentNo))
		}
	})
}
