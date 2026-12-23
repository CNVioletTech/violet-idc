package extplugin

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ConfigFunc 取后台为该插件填的配置（键集与清单 config_schema 一致）。
type ConfigFunc func(name string) map[string]string

// Transport 把一个动词送到插件并把 data 解回来：HTTP 服务（*Client）或 WASM 模块（pkg/wasmplugin）。
type Transport interface {
	CallInto(ctx context.Context, path string, body any, out any) error
}

// base 所有类型适配器的共同部分：清单 + 传输 + 配置来源。
type base struct {
	mf  *Manifest
	tr  Transport
	cfg ConfigFunc
}

func (b *base) Manifest() plugin.Manifest { return b.mf.ToPlugin() }

// ExternalPlugin 满足 plugin.External：运行时可替换、可注销。
func (b *base) ExternalPlugin() bool { return true }

// Remote 暴露远端清单（版本、能力）给后台展示。
func (b *base) Remote() *Manifest { return b.mf }

// Client 暴露 HTTP 客户端（健康检查用）；WASM 插件返回 nil。
func (b *base) Client() *Client {
	c, _ := b.tr.(*Client)
	return c
}

// envelope 每次调用的请求体：配置 + 动词入参。插件无状态，密钥不落在插件侧。
type envelope struct {
	Config map[string]string `json:"config"`
	Args   any               `json:"args"`
	Ctx    map[string]any    `json:"ctx"`
}

func (b *base) call(ctx context.Context, path string, args any, out any) error {
	cfg := map[string]string{}
	if b.cfg != nil {
		cfg = b.cfg(b.mf.Name)
	}
	return b.tr.CallInto(ctx, path, envelope{Config: cfg, Args: args, Ctx: map[string]any{"contract": ContractVersion}}, out)
}

// New 按清单类型构造 HTTP 服务插件的适配器。
func New(mf *Manifest, client *Client, cfg ConfigFunc) (plugin.Plugin, error) {
	if err := mf.Validate(); err != nil { // 先校验再解引用：mf 为 nil 时 Validate 会给出可读错误
		return nil, err
	}
	if client != nil {
		client.Timeouts = mf.Timeouts
	}
	return NewWithTransport(mf, client, cfg)
}

// NewWithTransport 按清单类型构造适配器，传输由调用方给（HTTP 或 WASM）。
func NewWithTransport(mf *Manifest, tr Transport, cfg ConfigFunc) (plugin.Plugin, error) {
	if err := mf.Validate(); err != nil {
		return nil, err
	}
	b := base{mf: mf, tr: tr, cfg: cfg}
	if f, ok := factoryFor(mf.Type); ok { // 业务包登记的类型（见 types.go）
		return f(mf, b.call)
	}
	switch mf.Type {
	case plugin.TypePayment:
		return &paymentAdapter{base: b}, nil
	case plugin.TypeNotification:
		return &notificationAdapter{base: b}, nil
	case plugin.TypeCaptcha:
		return &captchaAdapter{base: b}, nil
	case plugin.TypeRealName:
		return &realnameAdapter{base: b}, nil
	case plugin.TypeProvisioner:
		// 开通类由 HTTP 开通驱动承接（plugins/provisioner.NewExternalHTTPDriver），这里不构造
		return nil, fmt.Errorf("provisioner 类型请用 provisioner.NewExternalHTTPDriver 注册")
	}
	return nil, fmt.Errorf("不支持的插件类型 %q", mf.Type)
}

// ---------------------------------------------------------------- payment

type paymentAdapter struct{ base }

var _ plugin.PaymentPlugin = (*paymentAdapter)(nil)
var _ plugin.AmountVerifier = (*paymentAdapter)(nil)

type paymentCreateArgs struct {
	Subject    string `json:"subject"`
	OutTradeNo string `json:"out_trade_no"`
	Amount     string `json:"amount"`
	Currency   string `json:"currency"`
	BaseAmount string `json:"base_amount"`
	NotifyURL  string `json:"notify_url"`
	ReturnURL  string `json:"return_url"`
}

type paymentCreateResp struct {
	PayURL          string `json:"pay_url"`
	QRContent       string `json:"qr_content"`
	ChargedAmount   string `json:"charged_amount"`
	ChargedCurrency string `json:"charged_currency"`
	Instructions    string `json:"instructions"`
	Manual          bool   `json:"manual"`
}

func (p *paymentAdapter) CreatePayment(ctx context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	var out paymentCreateResp
	if err := p.call(ctx, "/payment/create", paymentCreateArgs{
		Subject: req.Subject, OutTradeNo: req.OutTradeNo, Amount: req.Amount, Currency: req.Currency,
		BaseAmount: req.BaseAmount, NotifyURL: req.NotifyURL, ReturnURL: req.ReturnURL,
	}, &out); err != nil {
		return nil, err
	}
	if out.PayURL == "" && out.Instructions == "" && out.QRContent == "" {
		return nil, errors.New("插件 /payment/create 既没返回 pay_url 也没返回付款指引")
	}
	if err := ValidateHTTPURL(out.PayURL); err != nil {
		return nil, fmt.Errorf("插件 /payment/create 返回的 pay_url 非法: %w", err)
	}
	return &plugin.PaymentResult{
		PayURL: out.PayURL, QRContent: out.QRContent, Instructions: out.Instructions, Manual: out.Manual,
		ChargedAmount: out.ChargedAmount, ChargedCurrency: out.ChargedCurrency,
	}, nil
}

type callbackArgs struct {
	Form       map[string][]string `json:"form"`
	Header     map[string][]string `json:"header"`
	BodyBase64 string              `json:"body_base64"`
}

type callbackResp struct {
	Paid           bool   `json:"paid"`
	OutTradeNo     string `json:"out_trade_no"`
	GatewayTradeNo string `json:"gateway_trade_no"`
	TotalAmount    string `json:"total_amount"`
	MerchantAppID  string `json:"merchant_app_id"`
	MerchantID     string `json:"merchant_id"`
}

func (p *paymentAdapter) VerifyCallback(ctx context.Context, cb plugin.CallbackData) (*plugin.PaymentNotify, error) {
	var out callbackResp
	if err := p.call(ctx, "/payment/verify-callback", callbackArgs{
		Form: cb.Form, Header: cb.Header, BodyBase64: base64.StdEncoding.EncodeToString(cb.Body),
	}, &out); err != nil {
		return nil, err
	}
	if out.OutTradeNo == "" {
		return nil, errors.New("插件 /payment/verify-callback 没返回 out_trade_no")
	}
	return &plugin.PaymentNotify{
		OutTradeNo: out.OutTradeNo, GatewayTradeNo: out.GatewayTradeNo, TotalAmount: out.TotalAmount, Paid: out.Paid,
		MerchantAppID: out.MerchantAppID, MerchantID: out.MerchantID,
	}, nil
}

func (p *paymentAdapter) Refund(ctx context.Context, req plugin.RefundRequest) (string, error) {
	if !p.mf.Has("refund") {
		return "", errors.New("该支付插件未声明支持退款（capabilities 缺 refund）")
	}
	var out struct {
		GatewayRefundNo string `json:"gateway_refund_no"`
	}
	if err := p.call(ctx, "/payment/refund", map[string]any{
		"out_trade_no": req.OutTradeNo, "refund_no": req.RefundNo, "amount": req.Amount,
		"total_amount": req.TotalAmount, "reason": req.Reason,
	}, &out); err != nil {
		return "", err
	}
	if out.GatewayRefundNo == "" {
		out.GatewayRefundNo = req.RefundNo
	}
	return out.GatewayRefundNo, nil
}

var _ plugin.QueryCapability = (*paymentAdapter)(nil)
var _ plugin.ManualRefund = (*paymentAdapter)(nil)

// RefundIsManual 清单没声明 refund：主程序不会调它退款，原路退回只登记，钱要管理员自己打（见 plugin.ManualRefund）。
func (p *paymentAdapter) RefundIsManual() bool { return !p.mf.Has("refund") }

// CanQuery 清单声明了 query 才能真的查单。没声明时下面的 Query 回的「没付」只是「不知道」，
// 订单服务据此不拿它决定关单、换单（cr-1210 pay-01）。
func (p *paymentAdapter) CanQuery() bool { return p.mf.Has("query") }

func (p *paymentAdapter) Query(ctx context.Context, outTradeNo string) (*plugin.PaymentQueryResult, error) {
	if !p.mf.Has("query") {
		// 「不知道」：补单接口靠它保持原来的应答；订单服务先看 CanQuery，不会把它当成「没付」
		return &plugin.PaymentQueryResult{Paid: false}, nil
	}
	var out struct {
		Paid           bool   `json:"paid"`
		GatewayTradeNo string `json:"gateway_trade_no"`
		TotalAmount    string `json:"total_amount"`
	}
	if err := p.call(ctx, "/payment/query", map[string]any{"out_trade_no": outTradeNo}, &out); err != nil {
		return nil, err
	}
	return &plugin.PaymentQueryResult{Paid: out.Paid, GatewayTradeNo: out.GatewayTradeNo, TotalAmount: out.TotalAmount}, nil
}

// VerifyAmount 人工/外部确认到账时核数量。未声明 verify_amount 能力时不核（与大多数网关一致，
// 金额核对由主程序按支付单做）。
func (p *paymentAdapter) VerifyAmount(ctx context.Context, outTradeNo, localAmount, notifiedAmount string) error {
	if !p.mf.Has("verify_amount") {
		return nil
	}
	return p.call(ctx, "/payment/verify-amount", map[string]any{
		"out_trade_no": outTradeNo, "local_amount": localAmount, "notified_amount": notifiedAmount,
	}, nil)
}

// ---------------------------------------------------------------- notification

type notificationAdapter struct{ base }

var _ plugin.NotificationPlugin = (*notificationAdapter)(nil)

func (n *notificationAdapter) Send(ctx context.Context, msg plugin.NotifyMessage) error {
	return n.call(ctx, "/notify/send", map[string]any{
		"to": msg.To, "subject": msg.Subject, "content": msg.Content, "html": msg.HTML,
		"vars": msg.Vars, "extra": msg.Extra,
	}, nil)
}

// ---------------------------------------------------------------- captcha

type captchaAdapter struct{ base }

var _ plugin.CaptchaPlugin = (*captchaAdapter)(nil)

func (c *captchaAdapter) ClientConfig(ctx context.Context) plugin.CaptchaClientConfig {
	var out struct {
		Mode   plugin.CaptchaMode `json:"mode"`
		Params map[string]string  `json:"params"`
	}
	cfg := plugin.CaptchaClientConfig{Provider: c.mf.Name, Mode: plugin.CaptchaModeWidget}
	if err := c.call(ctx, "/captcha/client-config", map[string]any{}, &out); err != nil {
		// 拿不到前端参数时登录页会渲染一个没有参数的验证码控件，随后 Verify 一律失败——
		// 插件一挂登录全挂。这里至少留一行日志，运营能顺着它找到原因。
		hlog.CtxWarnf(ctx, "[EXTPLUGIN] 验证码插件 %s 取前端参数失败: %v", c.mf.Name, err)
		return cfg
	}
	if out.Mode != "" {
		cfg.Mode = out.Mode
	}
	cfg.Params = out.Params
	return cfg
}

func (c *captchaAdapter) NewChallenge(ctx context.Context) (*plugin.CaptchaChallenge, error) {
	if !c.mf.Has("challenge") {
		return nil, plugin.ErrCaptchaNoChallenge
	}
	var out plugin.CaptchaChallenge
	if err := c.call(ctx, "/captcha/challenge", map[string]any{}, &out); err != nil {
		return nil, err
	}
	if out.ID == "" {
		return nil, errors.New("插件 /captcha/challenge 没返回 id")
	}
	return &out, nil
}

func (c *captchaAdapter) Verify(ctx context.Context, in plugin.CaptchaInput) error {
	if err := c.call(ctx, "/captcha/verify", map[string]any{
		"id": in.ID, "answer": in.Answer, "token": in.Token, "client_ip": in.ClientIP,
	}, nil); err != nil {
		return fmt.Errorf("%w: %v", plugin.ErrCaptchaFailed, err)
	}
	return nil
}

// ---------------------------------------------------------------- realname

type realnameAdapter struct{ base }

var _ plugin.RealNamePlugin = (*realnameAdapter)(nil)

func (r *realnameAdapter) Initialize(ctx context.Context, req plugin.RealNameInitRequest) (*plugin.RealNameInitResult, error) {
	var out struct {
		CertifyID string `json:"certify_id"`
	}
	if err := r.call(ctx, "/realname/init", map[string]any{
		"outer_order_no": req.OuterOrderNo, "cert_name": req.CertName, "cert_no": req.CertNo, "return_url": req.ReturnURL,
	}, &out); err != nil {
		return nil, err
	}
	if out.CertifyID == "" {
		return nil, errors.New("插件 /realname/init 没返回 certify_id")
	}
	return &plugin.RealNameInitResult{CertifyID: out.CertifyID}, nil
}

func (r *realnameAdapter) CertifyURL(ctx context.Context, certifyID string) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := r.call(ctx, "/realname/certify-url", map[string]any{"certify_id": certifyID}, &out); err != nil {
		return "", err
	}
	if err := ValidateHTTPURL(out.URL); err != nil {
		return "", fmt.Errorf("插件 /realname/certify-url 返回的地址非法: %w", err)
	}
	return out.URL, nil
}

func (r *realnameAdapter) Query(ctx context.Context, certifyID string) (*plugin.RealNameQueryResult, error) {
	var out struct {
		Done         bool   `json:"done"`
		Passed       bool   `json:"passed"`
		FailReason   string `json:"fail_reason"`
		IdentityInfo string `json:"identity_info"`
	}
	if err := r.call(ctx, "/realname/query", map[string]any{"certify_id": certifyID}, &out); err != nil {
		return nil, err
	}
	return &plugin.RealNameQueryResult{Done: out.Done, Passed: out.Passed, FailReason: out.FailReason, IdentityInfo: out.IdentityInfo}, nil
}
