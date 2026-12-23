package payment

import (
	"context"
	"crypto/md5" //nolint:gosec // 易支付协议指定 MD5 签名，非本系统选择
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// epayPlugin 易支付聚合渠道（彩虹易支付及各类兼容实现）。
//
// 协议：跳转 {base}/submit.php?pid&type&out_trade_no&notify_url&return_url&name&money&sign&sign_type=MD5
// 签名：参数按键 ASCII 升序拼 k=v&…（剔除空值与 sign/sign_type），末尾直接拼商户密钥，取 MD5 小写。
// 异步通知为 GET，参数含 trade_status=TRADE_SUCCESS；查单 {base}/api.php?act=order。
//
// 定位：国内长尾场景的聚合收款（个人码/四方），正式商户请优先官方支付宝/微信直连。
type epayPlugin struct {
	// cfgOverride 仅测试用：绕开 PluginManager 注入配置
	cfgOverride map[string]string
}

func (epayPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:    "epay",
		Type:    plugin.TypePayment,
		Title:   "易支付(聚合)",
		Version: "1.0.2",
		// 付费插件：授权证书的 features 里显式列出本插件标识才能启用
		// （license.Entitled，未启用授权的自建部署不受影响）。
		RequiresLicense: false, // 内置免费（见 plugin.FreePlugins），2026-09-08 产品决定
		Description:     "彩虹易支付协议聚合渠道：跳转收银台，支持支付宝/微信/QQ 等通道，MD5 签名 + 异步回调 + 主动查单",
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "网关地址", Type: plugin.FieldText, Required: true, Help: "易支付站点根地址，如 https://pay.example.com"},
			{Key: "pid", Label: "商户ID", Type: plugin.FieldText, Required: true},
			{Key: "key", Label: "商户密钥", Type: plugin.FieldPassword, Required: true, Secret: true},
			{Key: "pay_type", Label: "默认通道", Type: plugin.FieldSelect, Default: "alipay",
				Options: []plugin.Option{
					{Value: "alipay", Label: "支付宝"},
					{Value: "wxpay", Label: "微信"},
					{Value: "qqpay", Label: "QQ 钱包"},
				}},
			{Key: "notify_url", Label: "异步回调地址", Type: plugin.FieldText, Help: "留空用 https://本站域名/api/v1/payments/epay/notify（本站域名取配置文件的 APP_LICENSE_DOMAIN，没配就必须在这里填；需公网可达）"},
			{Key: "return_url", Label: "同步跳转地址", Type: plugin.FieldText},
		},
	}
}

func (p epayPlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("epay")
}

// EpaySign 计算易支付 MD5 签名（导出供回调 handler 与测试使用）。
func EpaySign(params map[string]string, key string) string {
	sum := md5.Sum([]byte(epaySignBase(params) + key)) //nolint:gosec
	return hex.EncodeToString(sum[:])
}

// epaySignBase 待签名串：非空参数按名字排序，拼成 k=v&k=v（协议规定不转义）。
func epaySignBase(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "sign" || k == "sign_type" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(params[k])
	}
	return sb.String()
}

func (p epayPlugin) CreatePayment(ctx context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	c := p.cfg()
	base := strings.TrimRight(c["base_url"], "/")
	if base == "" || c["pid"] == "" || c["key"] == "" {
		return nil, errors.New("epay: 网关地址/商户ID/密钥未配置")
	}
	notify := strings.TrimSpace(c["notify_url"])
	if notify == "" {
		notify = strings.TrimSpace(req.NotifyURL) // 插件配置优先，调用方按本站域名拼的地址兜底
	}
	if notify == "" {
		return nil, errNoNotifyURL("易支付：", "epay")
	}
	amount, err := chargeIn(ctx, req, "CNY", "易支付")
	if err != nil {
		return nil, err
	}
	params := map[string]string{
		"pid":          c["pid"],
		"type":         orDefaultStr(c["pay_type"], "alipay"),
		"out_trade_no": req.OutTradeNo,
		"notify_url":   notify,
		"return_url":   strings.TrimSpace(c["return_url"]),
		"name":         req.Subject,
		"money":        amount,
	}
	if req.ReturnURL != "" {
		params["return_url"] = strings.ReplaceAll(req.ReturnURL, "&", "%26")
	}
	params["sign"] = EpaySign(params, c["key"])
	params["sign_type"] = "MD5"

	q := url.Values{}
	for k, v := range params {
		if v != "" {
			q.Set(k, v)
		}
	}
	// 回调地址落日志：付了钱不到账时，第一件事就是看易支付会往哪儿回调
	// （按本站域名拼的地址，协议取反代头，反代没传协议头时会是 http）
	hlog.CtxInfof(ctx, "epay: 建单 out_trade_no=%s money=%s notify_url=%s", req.OutTradeNo, amount, notify)
	return fill(&plugin.PaymentResult{PayURL: base + "/submit.php?" + q.Encode()}, amount, "CNY"), nil
}

// VerifyCallback 验签易支付异步通知（GET 参数经 CallbackData.Form 传入）。
func (p epayPlugin) VerifyCallback(ctx context.Context, cb plugin.CallbackData) (*plugin.PaymentNotify, error) {
	c := p.cfg()
	// 密钥/商户ID 未配置时一律拒绝：EpaySign 用空 key 照样能算出一个合法签名，
	// 任何人按空密钥构造的回调都会验过去，等于白送订单。
	key := strings.TrimSpace(c["key"])
	pid := strings.TrimSpace(c["pid"])
	if key == "" || pid == "" {
		return nil, errors.New("epay: 商户ID/密钥未配置，拒绝回调")
	}
	params := map[string]string{}
	for k, vs := range cb.Form {
		if len(vs) > 0 {
			params[k] = vs[0]
		}
	}
	sign := params["sign"]
	if sign == "" {
		return nil, errors.New("epay: 回调缺少签名")
	}
	if subtle.ConstantTimeCompare([]byte(EpaySign(params, key)), []byte(strings.ToLower(sign))) != 1 {
		return nil, errors.New("epay: 回调验签失败")
	}
	// 支付通知里没有 notify_url。查整个待签名串，不要改成只查参数名
	if strings.Contains(epaySignBase(params), "notify_url=") {
		return nil, errors.New("epay: 不是支付通知，拒绝回调")
	}
	// 易支付的通知都带自己的交易号；没有就没法对账，也不是正常的通知
	if strings.TrimSpace(params["trade_no"]) == "" {
		return nil, errors.New("epay: 回调缺少 trade_no")
	}
	// pid 归属校验：与微信/支付宝同口径，防串号配置。
	// 回调不带 pid 同样拒绝——"没带就跳过校验"等于把校验交给攻击方决定。
	if params["pid"] == "" {
		return nil, errors.New("epay: 回调缺少 pid")
	}
	if params["pid"] != pid {
		return nil, fmt.Errorf("epay: 回调 pid 不匹配, want=%s got=%s", pid, params["pid"])
	}
	return &plugin.PaymentNotify{
		OutTradeNo:     params["out_trade_no"],
		GatewayTradeNo: params["trade_no"],
		TotalAmount:    money.Normalize(params["money"]),
		Paid:           params["trade_status"] == "TRADE_SUCCESS",
		MerchantID:     params["pid"],
	}, nil
}

// Refund 易支付协议无标准退款接口，各站台差异大，只登记退款单，由财务在
// 易支付后台/原渠道人工打款——与 usdt、offline 两个同样没有接口退款能力的
// 渠道保持同一口径。
//
// 为什么不能像以前那样返回 error：审批链路（payment_repo.AdminApproveRefund）
// 对「非退回余额」的退款一律要调渠道 Refund，任何 error 都会让整笔审批回滚。
// 于是 epay 渠道的订单**永远审批不过**：退款单卡在待审批，客户拿不到钱，
// 管理员也没有任何可选路径——退款去向读的是 refunds.remark(req.RefundMethod)，
// 而前端下单/退款申请从不传这个字段、管理端审批页也没有这个选项，
// 所以「改成退回余额」在产品上根本走不到。
//
// 返回的 gateway_refund_id 带 "epay-" 前缀，落在 refunds.gateway_refund_id 上，
// 就是财务的人工打款待办标记（对账时按前缀筛）。
func (epayPlugin) Refund(ctx context.Context, req plugin.RefundRequest) (string, error) {
	hlog.CtxWarnf(ctx, "[MANUAL-REFUND] epay 渠道不支持接口退款，退款单 %s（原交易 %s，金额 %s）"+
		"已登记为完成，请到易支付后台/原渠道人工打款",
		req.RefundNo, req.OutTradeNo, req.Amount)
	return "epay-" + req.RefundNo, nil
}

// RefundIsManual 钱要到易支付后台 / 原渠道人工打款（见 plugin.ManualRefund）。
func (epayPlugin) RefundIsManual() bool { return true }

// Query 主动查单：GET {base}/api.php?act=order&pid=&key=&out_trade_no=
func (p epayPlugin) Query(ctx context.Context, outTradeNo string) (*plugin.PaymentQueryResult, error) {
	c := p.cfg()
	base := strings.TrimRight(c["base_url"], "/")
	if base == "" {
		return nil, errors.New("epay: 网关地址未配置")
	}
	q := url.Values{
		"act":          {"order"},
		"pid":          {c["pid"]},
		"key":          {c["key"]},
		"out_trade_no": {outTradeNo},
	}
	reqURL := base + "/api.php?" + q.Encode()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("epay query: %w", httpx.StripURLError(err))
	}
	// 不跟随重定向：查询 URL 的 query 里带着商户 key，302 会把整条 URL 送走
	resp, err := (&http.Client{Timeout: 15 * time.Second, CheckRedirect: httpx.NoRedirect}).Do(httpReq)
	if err != nil {
		// 只留底层原因：*url.Error 带着完整地址，查询串里有商户 key（cr-1210 pay-07）
		return nil, fmt.Errorf("epay query: %w", httpx.StripURLError(err))
	}
	defer resp.Body.Close()
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	var r struct {
		Code    any    `json:"code"`
		Msg     string `json:"msg"`
		Status  any    `json:"status"`
		TradeNo string `json:"trade_no"`
		Money   string `json:"money"`
	}
	if err := sonic.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("epay query: 响应解析失败: %.200s", string(data))
	}
	// code=1 表示查询成功；status=1 表示已支付（协议里两者都常见字符串/数字混用）
	toInt := func(v any) int {
		switch n := v.(type) {
		case float64:
			return int(n)
		case string:
			if n == "1" {
				return 1
			}
		}
		return 0
	}
	if toInt(r.Code) != 1 {
		if epayTradeNotExist(r.Msg) {
			// 易支付那边没有这笔单：下单只拼了跳转地址，客户的浏览器没打开过付款页，这笔一定没付（第二轮复核 N2a）
			return nil, fmt.Errorf("%w: epay query: %.200s", plugin.ErrTradeNotExist, string(data))
		}
		return nil, fmt.Errorf("epay query: 查询失败: %.200s", string(data))
	}
	return &plugin.PaymentQueryResult{
		GatewayTradeNo: r.TradeNo,
		Paid:           toInt(r.Status) == 1,
		TotalAmount:    money.Normalize(r.Money),
	}, nil
}

// epayTradeNotExist 易支付查单失败时的 msg 是不是「没有这笔单」。易支付是一类兼容协议、各家实现的报错文案不统一，
// 常见的是「订单号不存在」「订单不存在」「交易不存在」「商户订单号不存在」；英文实现回 order / trade not exist（not found）。
// 「商户不存在」「商户号错误」「KEY 校验失败」「签名错误」这类配置错误不算（那是查不清，不能当没付）；
// 一条里既说没有这笔单、又提到商户号 / 密钥 / 签名的，也按查不清。
// 「商户订单号 / 商户单号」说的就是 out_trade_no（第三轮复核 三-P2-3：原来带「商户」两字的一律排除，它也被排除了），
// 先把它换成「订单号」再判断。
func epayTradeNotExist(msg string) bool {
	m := strings.ToLower(strings.TrimSpace(msg))
	for _, alias := range []string{"商户订单号", "商户订单", "商户单号", "merchant order"} {
		m = strings.ReplaceAll(m, alias, "订单号")
	}
	if m == "" {
		return false
	}
	for _, cfgErr := range []string{"商户", "merchant", "pid", "密钥", "签名", "key", "sign"} {
		if strings.Contains(m, cfgErr) {
			return false
		}
	}
	if strings.Contains(m, "不存在") && (strings.Contains(m, "订单") || strings.Contains(m, "交易")) {
		return true
	}
	return (strings.Contains(m, "order") || strings.Contains(m, "订单号") || strings.Contains(m, "trade")) &&
		(strings.Contains(m, "not exist") || strings.Contains(m, "not found") || strings.Contains(m, "does not exist"))
}

func orDefaultStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func init() { plugin.Register(epayPlugin{}) }
