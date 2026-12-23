// Package payment 收敛所有支付渠道插件。
// 各插件在 init() 里 plugin.Register 自注册；被 blank import 触发即可。
package payment

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alipay"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	alipaysdk "github.com/smartwalle/alipay/v3"
)

// alipayPlugin 支付宝渠道。配置驱动：优先用后台插件配置，缺项回退环境变量。
type alipayPlugin struct{}

// 支付宝的支付产品（需求表 #4）。站长签了哪种在后台勾哪种，前台按设备场景挑。
const (
	alipayPage      = "page"      // 电脑网站支付 alipay.trade.page.pay（FAST_INSTANT_TRADE_PAY）：整页跳支付宝收银台
	alipayPrecreate = "precreate" // 当面付 / 订单码支付（扫码）alipay.trade.precreate：拿 qr_code，页面里画码让手机支付宝扫
	alipayWap       = "wap"       // 手机网站支付 alipay.trade.wap.pay（QUICK_WAP_WAY）：手机浏览器整页跳，拉起支付宝 App
)

var alipayProducts = []productDef{
	{key: alipayPage, cfgKey: "product_page", title: "电脑网站支付", def: true, legacy: true,
		help: "支付宝开放平台 › 应用 › 产品绑定里「电脑网站支付」已生效才勾。整页跳到支付宝收银台；手机上打开也能付"},
	{key: alipayPrecreate, cfgKey: "product_precreate", title: "当面付 / 订单码支付（扫码）",
		help: "签了能扫码收款的「当面付」或「订单码支付」才勾（不要求网站，个体户也能签）。本站页面里出支付宝付款码，" +
			"用支付宝扫一扫付款；签不下电脑网站支付时用它收款。还要在下面「扫码收款签的是」选对产品码"},
	{key: alipayWap, cfgKey: "product_wap", title: "手机网站支付",
		help: "支付宝开放平台 › 应用 › 产品绑定里「手机网站支付」已生效才勾（要求网站能访问、与签约登记的网站一致）。" +
			"手机浏览器里整页跳到支付宝，能直接拉起支付宝 App 付款。不用另填配置项"},
}

// alipayPrefs 场景 → 这个场景下能用的产品，按优先顺序；扫码类排在最后（挑不到退回扫码）。
var alipayPrefs = map[string][]string{
	// 手机网站支付不放电脑：电脑上没有支付宝 App 可拉，只签了它的站电脑上提示换手机
	plugin.ScenePC: {alipayPage, alipayPrecreate},
	// 手机上手机网站支付最顺（直接拉起支付宝 App），电脑网站支付在手机上也能付，付款码要截图再扫排最后
	plugin.SceneMobile: {alipayWap, alipayPage, alipayPrecreate},
	plugin.SceneAlipay: {alipayWap, alipayPage, alipayPrecreate},
	// 微信会拦支付宝的页面；付款码截图后能用支付宝扫，排前面。挑到跳转类时不建单，
	// 回 open_in_browser 让客户换到浏览器（见 PlanPayment）
	plugin.SceneWechat: {alipayPrecreate, alipayWap, alipayPage},
}

// precreate 当面付·扫码支付：服务端调 alipay.trade.precreate 拿 qr_code（https://qr.alipay.com/…），
// 前端在本站页面里画成二维码让手机支付宝扫（pay_mode=qrcode）。码 2 小时内有效。
//
// 产品码按签约走（后台「扫码收款签的是」）：2024 年以前签的当面付是 FACE_TO_FACE_PAYMENT；
// 支付宝 2024-05 起把扫码收款单列成「订单码支付」，产品码 QR_CODE_OFFLINE，2024-11 起当面付文档
// 不再含扫码，之后新签的多半是订单码支付。传错支付宝会拒单。
//
// pay_url 也填 qr_code：没升级的老前端会整页跳过去，在手机上那是支付宝自己的付款落地页，
// 总比什么都没有强；新前端按 pay_mode 画码，不跳。
func (o alipayOrder) precreate(ctx context.Context) (*plugin.PaymentResult, error) {
	var pc alipaysdk.TradePreCreate
	pc.NotifyURL = o.notifyURL
	pc.Subject = o.req.Subject
	pc.OutTradeNo = o.req.OutTradeNo
	pc.TotalAmount = o.amount
	pc.ProductCode = o.precreateProductCode
	pc.AppAuthToken = o.token
	// 码的有效期定死成 FreshCodeTTL：订单服务在这之内同一订单再点回同一张码，过了才申请新码、关旧码；
	// 网关这边同时到期，旧码就不会在本地换了新码以后还能付（cr-1210 pay-02）
	pc.TimeoutExpress = fmt.Sprintf("%dm", int(plugin.FreshCodeTTL/time.Minute))
	rsp, err := o.c.TradePreCreate(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("支付宝扫码下单失败：%w", err)
	}
	if !rsp.IsSuccess() {
		return nil, fmt.Errorf("支付宝扫码下单被拒：code=%s sub_code=%s sub_msg=%s（常见原因：没签约当面付 / 订单码支付、"+
			"应用没绑定这个产品、「扫码收款签的是」选错了——现在用的产品码 %s）",
			rsp.Code, rsp.SubCode, rsp.SubMsg, pc.ProductCode)
	}
	qr := strings.TrimSpace(rsp.QRCode)
	if qr == "" {
		return nil, fmt.Errorf("支付宝当面付下单没有返回二维码（out_trade_no=%s）", o.req.OutTradeNo)
	}
	hlog.CtxInfof(ctx, "alipay: precreate 建单 out_trade_no=%s app_id=%s amount=%s notify_url=%s",
		o.req.OutTradeNo, o.cfg.AppID, o.amount, o.notifyURL)
	return &plugin.PaymentResult{Mode: plugin.PayModeQRCode, PayURL: qr, QRContent: qr}, nil
}

// wapPay 手机网站支付：拼出 alipay.trade.wap.pay 的跳转地址，前端整页跳过去（pay_mode=redirect），
// 支付宝的 H5 收银台会拉起支付宝 App；在支付宝 App 里打开直接进收银台。
//
// quit_url（付款中途点「退出」回哪）用发起付款的页面，没有就用同步跳转地址。
func (o alipayOrder) wapPay(ctx context.Context) (*plugin.PaymentResult, error) {
	var wp alipaysdk.TradeWapPay
	wp.NotifyURL = o.notifyURL
	wp.ReturnURL = o.returnURL
	wp.Subject = o.req.Subject
	wp.OutTradeNo = o.req.OutTradeNo
	wp.TotalAmount = o.amount
	wp.ProductCode = "QUICK_WAP_WAY"
	wp.AppAuthToken = o.token
	wp.QuitURL = o.req.PageURL
	if wp.QuitURL == "" {
		wp.QuitURL = o.returnURL
	}
	u, err := o.c.TradeWapPay(wp)
	if err != nil {
		return nil, fmt.Errorf("alipay trade wap pay: %w", err)
	}
	hlog.CtxInfof(ctx, "alipay: wap.pay 建单 out_trade_no=%s app_id=%s amount=%s url_len=%d notify_url=%s return_url=%s",
		o.req.OutTradeNo, o.cfg.AppID, o.amount, len(u.String()), o.notifyURL, o.returnURL)
	return &plugin.PaymentResult{PayURL: u.String()}, nil
}

func (alipayPlugin) Manifest() plugin.Manifest {
	fields := []plugin.ConfigField{
		{Key: "app_id", Label: "AppID", Type: plugin.FieldText, Required: true},
		{Key: "private_key", Label: "应用私钥", Type: plugin.FieldTextarea, Required: true, Secret: true},
		{Key: "alipay_public_key", Label: "支付宝公钥", Type: plugin.FieldTextarea, Required: true, Secret: true},
		{Key: "gateway_url", Label: "网关地址", Type: plugin.FieldText, Default: "https://openapi.alipay.com/gateway.do"},
		{Key: "notify_url", Label: "异步回调地址", Type: plugin.FieldText, Help: "须公网可达，如 https://域名/api/v1/payments/alipay/notify；留空用配置文件里的本站域名（APP_LICENSE_DOMAIN）拼，没配就必须在这里填"},
		{Key: "return_url", Label: "同步跳转地址", Type: plugin.FieldText},
	}
	for _, d := range alipayProducts {
		fields = append(fields, d.switchField())
	}
	// 选项文字要短：控制台下拉框选中后只显示一行（前端回报原来的长文字被截成「当面付（FACE_TO_FACE_PAYMENT，以前签的…」），
	// 产品码和怎么选写在帮助文字里
	fields = append(fields, plugin.ConfigField{Key: "precreate_product_code", Label: "扫码收款签的是", Type: plugin.FieldSelect,
		Default: precreateF2F, Options: []plugin.Option{
			{Label: "当面付", Value: precreateF2F},
			{Label: "订单码支付", Value: precreateQROffline},
		},
		Help: "只在勾了「当面付 / 订单码支付」时有用，到支付宝商家平台 › 产品中心看签的是哪个：" +
			"2024 年以前签的、能扫码收款的当面付选「当面付」（产品码 FACE_TO_FACE_PAYMENT）；" +
			"2024 年起支付宝把扫码收款单列成「订单码支付」，新签的选它（产品码 QR_CODE_OFFLINE）。选错了下单会被支付宝拒绝，报错里有原话"})
	return plugin.Manifest{
		Name:         "alipay",
		Type:         plugin.TypePayment,
		Title:        "支付宝",
		Version:      "1.1.0",
		Description:  "支付宝电脑网站支付（page.pay）、手机网站支付（wap.pay）、当面付 / 订单码扫码（precreate）+ 回调验签 + 退款 + 查单；按已签约的产品勾选，前台按设备自动挑",
		ConfigSchema: fields,
	}
}

// rawConfig 后台插件配置原样（产品开关只在这里，不走环境变量）。
func (alipayPlugin) rawConfig() map[string]string {
	if globals.PluginManager != nil {
		return globals.PluginManager.Config("alipay")
	}
	return map[string]string{}
}

// 当面付 / 订单码的产品码（alipay.trade.precreate 的 product_code）。
const (
	precreateF2F       = "FACE_TO_FACE_PAYMENT"
	precreateQROffline = "QR_CODE_OFFLINE"
)

func precreateProductCode(cfg map[string]string) string {
	if strings.TrimSpace(cfg["precreate_product_code"]) == precreateQROffline {
		return precreateQROffline
	}
	return precreateF2F
}

// alipayInWechatHint 微信里只有支付宝跳转类产品可用时给客户的提示。
const alipayInWechatHint = "微信里打不开支付宝付款页面。请点右上角「···」，选择「在浏览器打开」，在浏览器里重新点付款。"

// PlanPayment 按设备场景在勾选的产品里挑一个（plugin.PaymentPlanner）。
// 当面付同一单号不能重复申请二维码：标 Fresh，订单服务记下这次的码，有效期内同一订单再点回同一张，过期或已关才新建支付单。
//
// 微信里挑到的是跳转类产品（电脑网站 / 手机网站支付，说明没勾当面付）：微信会把支付宝页面拦下来，
// 跳过去付不了。标 OpenInBrowser，调用方不建支付单、回 pay_mode=open_in_browser，
// 免得客户每被拦一次就留一张待支付单；客户换到浏览器里重新点付款即可。
//
// 只对带了发起页（page_url）的新前端这样做：老前端不认识 open_in_browser，pay_url 又是空的，
// 会被当成「已付清」提示成功。老前端照旧拿跳转地址（行为与升级前一致）。
func (p alipayPlugin) PlanPayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentPlan, error) {
	scene := plugin.ResolveScene(req.Scene, "")
	d, err := pickProduct("支付宝", alipayProducts, alipayPrefs, p.rawConfig(), scene)
	if err != nil {
		return nil, err
	}
	plan := &plugin.PaymentPlan{Product: d.key, Legacy: d.legacy, Fresh: d.key == alipayPrecreate}
	if scene == plugin.SceneWechat && (d.key == alipayPage || d.key == alipayWap) && strings.TrimSpace(req.PageURL) != "" {
		plan.OpenInBrowser = alipayInWechatHint
	}
	return plan, nil
}

// ProductFor 结账页列支付方式用（plugin.ProductLister）。
func (p alipayPlugin) ProductFor(scene string) (string, string) {
	return productFor("支付宝", alipayProducts, alipayPrefs, p.rawConfig(), scene)
}

// effectiveConfig 合并"插件配置(优先) + 环境变量(兜底)"。
func (p alipayPlugin) effectiveConfig() (cfg alipay.Config, notifyURL, returnURL, appAuthToken string) {
	pc := p.rawConfig()
	env := globals.Cfg.Alipay
	pick := func(k, fallback string) string {
		if v := strings.TrimSpace(pc[k]); v != "" {
			return v
		}
		return fallback
	}
	cfg = alipay.Config{
		AppID:           pick("app_id", env.AppID),
		PrivateKey:      pick("private_key", env.PrivateKey),
		AlipayPublicKey: pick("alipay_public_key", env.AlipayPublicKey),
		GatewayURL:      pick("gateway_url", env.GatewayURL),
		AppAuthToken:    pick("app_auth_token", env.AppAuthToken),
	}
	notifyURL = pick("notify_url", env.NotifyURL)
	returnURL = pick("return_url", env.ReturnURL)
	appAuthToken = cfg.AppAuthToken
	return
}

func (p alipayPlugin) CreatePayment(ctx context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	plan := req.Plan
	if plan == nil {
		var err error
		if plan, err = p.PlanPayment(ctx, req); err != nil {
			return nil, err
		}
	}
	cfg, notifyURL, returnURL, token := p.effectiveConfig()
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return nil, err
	}
	// 插件配置优先；没配才用调用方按本站域名拼的地址。两处都空 = 支付宝
	// 收不到回调地址，用户付完钱订单永远待支付 —— 首次部署最容易踩的坑，直接拒绝下单。
	if notifyURL == "" {
		notifyURL = req.NotifyURL
	}
	if strings.TrimSpace(notifyURL) == "" {
		return nil, errNoNotifyURL("支付宝：", "alipay")
	}
	if req.ReturnURL != "" {
		returnURL = req.ReturnURL
	}
	amount, err := chargeIn(ctx, req, "CNY", "支付宝")
	if err != nil {
		return nil, err
	}
	o := alipayOrder{c: c, cfg: cfg, req: req, plan: plan, amount: amount, notifyURL: notifyURL, returnURL: returnURL, token: token,
		precreateProductCode: precreateProductCode(p.rawConfig())}
	var res *plugin.PaymentResult
	switch plan.Product {
	case alipayPage:
		res, err = o.pagePay(ctx)
	case alipayPrecreate:
		res, err = o.precreate(ctx)
	case alipayWap:
		res, err = o.wapPay(ctx)
	default:
		return nil, fmt.Errorf("支付宝：不认识的支付产品 %q", plan.Product)
	}
	if err != nil {
		return nil, err
	}
	res.Product = plan.Product
	return fill(res, amount, "CNY"), nil
}

// alipayOrder 一次下单要用的全部东西（各产品共用）。
type alipayOrder struct {
	c         *alipaysdk.Client
	cfg       alipay.Config
	req       plugin.PaymentRequest
	plan      *plugin.PaymentPlan
	amount    string // 已换成人民币
	notifyURL string
	returnURL string
	token     string // app_auth_token（服务商代调用）

	precreateProductCode string // 当面付 / 订单码的产品码
}

// pagePay 电脑网站支付：拼出 alipay.trade.page.pay 的跳转地址，前端整页跳过去。
func (o alipayOrder) pagePay(ctx context.Context) (*plugin.PaymentResult, error) {
	c, cfg, req, amount, notifyURL, returnURL, token := o.c, o.cfg, o.req, o.amount, o.notifyURL, o.returnURL, o.token
	var pp alipaysdk.TradePagePay
	pp.NotifyURL = notifyURL
	pp.ReturnURL = returnURL
	pp.Subject = req.Subject
	pp.OutTradeNo = req.OutTradeNo
	pp.TotalAmount = amount
	pp.ProductCode = "FAST_INSTANT_TRADE_PAY"
	pp.AppAuthToken = token
	u, err := c.TradePagePay(pp)
	if err != nil {
		return nil, fmt.Errorf("alipay trade page pay: %w", err)
	}
	// 电脑端打开后落到 alipay.com/x/notFound.htm 这类问题要对着日志查：用的哪个网关、哪个应用、
	// 地址多长、回调与回跳地址是什么（不记签名）
	hlog.CtxInfof(ctx, "alipay: page.pay 建单 out_trade_no=%s app_id=%s gateway=%s://%s%s amount=%s url_len=%d notify_url=%s return_url=%s",
		req.OutTradeNo, cfg.AppID, u.Scheme, u.Host, u.Path, amount, len(u.String()), notifyURL, returnURL)
	return &plugin.PaymentResult{PayURL: u.String(), QRContent: u.String()}, nil
}

// alipayMerchantMatches 判断回调声明的收款方是否是我方配置的商户。
//
// 取值优先 auth_app_id 后 app_id：走 ISV 代调用（配了 app_auth_token）时
// app_id 是服务商自己的应用，真正的商户应用在 auth_app_id；直连模式下
// auth_app_id 通常为空，回落到 app_id。
//
// wantAppID 为空表示未配置商户号——此时无从比对，放行并由验签兜底，
// 不能因为配置缺失就把所有回调拒掉（会直接打挂尚未填完配置的环境）。
func alipayMerchantMatches(wantAppID, notifyAppID, notifyAuthAppID string) bool {
	want := strings.TrimSpace(wantAppID)
	if want == "" {
		return true
	}
	got := strings.TrimSpace(notifyAuthAppID)
	if got == "" {
		got = strings.TrimSpace(notifyAppID)
	}
	return got == want
}

func (p alipayPlugin) VerifyCallback(ctx context.Context, cb plugin.CallbackData) (*plugin.PaymentNotify, error) {
	cfg, _, _, _ := p.effectiveConfig()
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return nil, err
	}
	values := url.Values{}
	for k, vs := range cb.Form {
		for _, v := range vs {
			values.Add(k, v)
		}
	}
	// 后台只支持「支付宝公钥」模式，这种模式的通知不带证书号
	if _, ok := values["alipay_cert_sn"]; ok {
		return nil, errors.New("alipay: 通知里带了证书号，当前是公钥模式，拒绝回调")
	}
	n, err := c.DecodeNotification(ctx, values)
	if err != nil {
		return nil, err
	}

	// 校验收款方身份。DecodeNotification 只验了签名，而签名通过 ≠ 这笔钱付给我们：
	// 证书模式下校验的是支付宝证书链，任何商户的合法回调都签得过。不比对 app_id
	// 就只剩"单号命中我方待支付记录 + 金额一致"这一道防线。
	//
	// 比对对象按是否走 ISV 代调用区分：带 app_auth_token 时 app_id 是服务商自己的，
	// 商户 id 在 auth_app_id；直连模式下 auth_app_id 可能为空，回落到 app_id。
	if !alipayMerchantMatches(cfg.AppID, n.AppId, n.AuthAppId) {
		return nil, fmt.Errorf("alipay: 回调 app_id 不匹配, want=%s app_id=%s auth_app_id=%s out_trade_no=%s",
			cfg.AppID, n.AppId, n.AuthAppId, n.OutTradeNo)
	}

	return &plugin.PaymentNotify{
		OutTradeNo:     n.OutTradeNo,
		GatewayTradeNo: n.TradeNo,
		TotalAmount:    n.TotalAmount,
		Paid:           alipay.PaidStatus(n.TradeStatus),
		MerchantAppID:  n.AppId,
		MerchantID:     n.SellerId,
	}, nil
}

func (p alipayPlugin) Refund(ctx context.Context, req plugin.RefundRequest) (string, error) {
	cfg, _, _, token := p.effectiveConfig()
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return "", err
	}
	rsp, err := c.TradeRefund(ctx, alipaysdk.TradeRefund{
		OutTradeNo:   req.OutTradeNo,
		RefundAmount: req.Amount,
		RefundReason: req.Reason,
		OutRequestNo: req.RefundNo,
		AppAuthToken: token,
	})
	if err != nil {
		return "", fmt.Errorf("alipay trade refund: %w", err)
	}
	if !rsp.IsSuccess() {
		return "", fmt.Errorf("alipay trade refund rejected: code=%s sub_code=%s sub_msg=%s", rsp.Code, rsp.SubCode, rsp.SubMsg)
	}
	return rsp.TradeNo, nil
}

func (p alipayPlugin) Query(ctx context.Context, outTradeNo string) (*plugin.PaymentQueryResult, error) {
	cfg, _, _, token := p.effectiveConfig()
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return nil, err
	}
	rsp, err := c.TradeQuery(ctx, alipaysdk.TradeQuery{OutTradeNo: outTradeNo, AppAuthToken: token})
	if err != nil {
		return nil, fmt.Errorf("alipay trade query: %w", err)
	}
	if rsp.IsFailure() {
		if rsp.SubCode == "ACQ.TRADE_NOT_EXIST" {
			// 交易不存在：客户没打开过付款页 / 没扫过码，这笔一定没付（换渠道时可以放心关，2.6.3.1 A1）
			return nil, fmt.Errorf("%w: alipay %s %s", plugin.ErrTradeNotExist, rsp.SubCode, rsp.SubMsg)
		}
		return nil, fmt.Errorf("alipay trade query failed: %s %s", rsp.SubCode, rsp.SubMsg)
	}
	return &plugin.PaymentQueryResult{
		GatewayTradeNo: rsp.TradeNo,
		Paid:           rsp.TradeStatus == alipaysdk.TradeStatusSuccess || rsp.TradeStatus == alipaysdk.TradeStatusFinished,
		TotalAmount:    rsp.TotalAmount,
	}, nil
}

func init() { plugin.Register(alipayPlugin{}) }
