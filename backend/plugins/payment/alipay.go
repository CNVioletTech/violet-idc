// Package payment 收敛所有支付渠道插件。
// 各插件在 init() 里 plugin.Register 自注册；被 blank import 触发即可。
package payment

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alipay"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	alipaysdk "github.com/smartwalle/alipay/v3"
)

// alipayPlugin 支付宝渠道。配置驱动：优先用后台插件配置，缺项回退环境变量。
type alipayPlugin struct{}

func (alipayPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "alipay",
		Type:        plugin.TypePayment,
		Title:       "支付宝",
		Version:     "1.0.2",
		Description: "支付宝 PC 网页支付（alipay.trade.page.pay）+ 回调验签 + 退款 + 查单",
		ConfigSchema: []plugin.ConfigField{
			{Key: "app_id", Label: "AppID", Type: plugin.FieldText, Required: true},
			{Key: "private_key", Label: "应用私钥", Type: plugin.FieldTextarea, Required: true, Secret: true},
			{Key: "alipay_public_key", Label: "支付宝公钥", Type: plugin.FieldTextarea, Required: true, Secret: true},
			{Key: "gateway_url", Label: "网关地址", Type: plugin.FieldText, Default: "https://openapi.alipay.com/gateway.do"},
			{Key: "notify_url", Label: "异步回调地址", Type: plugin.FieldText, Help: "须公网可达，如 https://域名/api/v1/payments/alipay/notify"},
			{Key: "return_url", Label: "同步跳转地址", Type: plugin.FieldText},
		},
	}
}

// effectiveConfig 合并"插件配置(优先) + 环境变量(兜底)"。
func (alipayPlugin) effectiveConfig() (cfg alipay.Config, notifyURL, returnURL, appAuthToken string) {
	pc := map[string]string{}
	if globals.PluginManager != nil {
		pc = globals.PluginManager.Config("alipay")
	}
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
	cfg, notifyURL, returnURL, token := p.effectiveConfig()
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return nil, err
	}
	// 插件配置优先；没配才用调用方按请求域名推导的地址。两处都空 = 支付宝
	// 收不到回调地址，用户付完钱订单永远待支付 —— 首次部署最容易踩的坑。
	if notifyURL == "" {
		notifyURL = req.NotifyURL
	}
	if req.ReturnURL != "" {
		returnURL = req.ReturnURL
	}
	amount, err := chargeIn(ctx, req, "CNY", "支付宝")
	if err != nil {
		return nil, err
	}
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
	return fill(&plugin.PaymentResult{PayURL: u.String(), QRContent: u.String()}, amount, "CNY"), nil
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
		return nil, fmt.Errorf("alipay trade query failed: %s %s", rsp.SubCode, rsp.SubMsg)
	}
	return &plugin.PaymentQueryResult{
		GatewayTradeNo: rsp.TradeNo,
		Paid:           rsp.TradeStatus == alipaysdk.TradeStatusSuccess || rsp.TradeStatus == alipaysdk.TradeStatusFinished,
		TotalAmount:    rsp.TotalAmount,
	}, nil
}

func init() { plugin.Register(alipayPlugin{}) }
