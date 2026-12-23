package plugin

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// PaymentPlugin 支付渠道插件接口。
// 支付宝/微信等把网关封装实现该接口，核心通过 registry 分发，不再硬编码 switch。
type PaymentPlugin interface {
	Plugin

	// CreatePayment 生成支付：返回支付跳转链接或二维码内容（前端渲染二维码）。
	CreatePayment(ctx context.Context, req PaymentRequest) (*PaymentResult, error)

	// VerifyCallback 验签并解析异步回调；验签失败返回 error。
	// 调用方拿到 PaymentNotify 后须再校验金额与业务状态。
	VerifyCallback(ctx context.Context, cb CallbackData) (*PaymentNotify, error)

	// Refund 发起退款；返回网关退款单号（幂等键为 req.RefundNo）。
	Refund(ctx context.Context, req RefundRequest) (gatewayRefundNo string, err error)

	// Query 主动查单（回调丢失时对账补单）。
	Query(ctx context.Context, outTradeNo string) (*PaymentQueryResult, error)
}

// PaymentRequest 发起支付的入参。
type PaymentRequest struct {
	Subject    string // 订单标题
	OutTradeNo string // 商户支付单号（payments.payment_no）
	Amount     string // 金额（Currency 币种，两位小数字符串）
	Currency   string // Amount 的币种；空 = 记账本位币。只收特定币种的网关（支付宝/微信只收 CNY）自己换算
	// BaseAmount 同一笔钱的本位币记账额（payments.amount）。网关只收的币种恰好是本位币时
	// 直接收这个数：结算币按锁定汇率折出去、再按当前汇率折回来，两头取整后几乎不可能
	// 等于记账额，回调核对必然失败。空 = 与 Amount 同币种时不需要。
	BaseAmount string
	NotifyURL  string // 调用方按当前请求推导的异步回调地址，**兜底**用：插件配置里显式填写的 notify_url 优先
	ReturnURL  string // 同步跳转地址

	// 以下几项给分产品的渠道（支付宝、微信，见 payproduct.go）挑产品、下单用；其它渠道忽略。
	Scene     string // 设备场景 pc / mobile / wechat / alipay（调用方已按 User-Agent 兜底，不会是空）
	ClientIP  string // 付款人 IP（微信 H5 下单必填 scene_info.payer_client_ip）
	PageURL   string // 发起付款的页面：网页授权完回跳这里；手机网站支付「中途退出」回这里。调用方已校验是本站地址
	OAuthCode string // 网页授权回跳带回来的 code（微信 code / 支付宝 auth_code），JSAPI 用它换付款人标识
	// Plan 调用方先用 PlanFor 拿到的计划；为 nil 时插件自己按上面几项现挑（plugincheck 之类的直接调用）。
	Plan *PaymentPlan
}

// PaymentResult 发起支付的结果。
type PaymentResult struct {
	// PayURL 支付跳转链接或二维码承载内容（前端可渲染成二维码）。
	// 前端到底跳转还是画码看 Presentation()，不要直接拿它跳。
	PayURL string
	// ChargedAmount / ChargedCurrency 网关实际收多少、什么币：插件换算过币种时填，
	// 调用方据此更新支付单的 foreign_amount/currency，回调时按这个数核对。
	ChargedAmount   string
	ChargedCurrency string
	// QRContent 若渲染二维码所用的原始内容（当面付短码等，可为空）。
	QRContent string
	// Instructions 付款指引（线下渠道用：收款账户、转账备注、到账说明等）。
	// 网关渠道通常为空；前端有值时展示指引区。
	Instructions string
	// Manual 为真表示该渠道无网关自动回调，需人工/外部确认到账
	// （对公转账、USDT 等）。前端据此提示"付款后等待确认"。
	Manual bool

	// Mode 插件明确指定的展示方式（jsapi / oauth，或者当面付在支付宝里要的 qrcode）；
	// 空 = 按结果形状推（老插件、外部插件都不用填），见 Presentation。
	Mode string
	// Product 实际用的支付产品（分产品的渠道才有），原样回给前端的 pay_product。
	Product string
	// JSAPIParams pay_mode=jsapi 时前端调起收银台的参数：
	//   微信：appId / timeStamp / nonceStr / package / signType / paySign，原样交给 WeixinJSBridge getBrandWCPayRequest；
	//   支付宝：tradeNO，交给 AlipayJSBridge tradePay。
	JSAPIParams map[string]string
}

// 前端拿到支付结果后怎么展示（充值 / 订单支付接口的 pay_mode 字段）。
//
// PayURL 这个名字让人以为「拿来跳转就行」，但微信 Native 给的是 weixin://wxpay/bizpayurl
// 这种**只能生成二维码让手机扫**的内容：前端整页跳过去，电脑上拉起微信电脑版、
// 手机上弹「打开外部应用」，两边都付不了（2026-12 需求表 #1）。展示方式必须由后端说清楚，
// 不能让前端去猜 URL 的协议头。
const (
	PayModeRedirect = "redirect" // 整页跳转 PayURL（支付宝电脑网站支付、易支付收银台、外部插件的 http 链接）
	PayModeQRCode   = "qrcode"   // 页面内把 QRContent 画成二维码让手机扫（微信 Native、支付宝当面付）
	PayModeManual   = "manual"   // 线下 / 人工确认：展示 Instructions（USDT 时 QRContent 是收款地址）
	PayModePaid     = "paid"     // 已付清，无需再付（订单余额支付，由订单服务直接填）
	// PayModeJSAPI 在微信 / 支付宝 App 里直接调起收银台：参数在 jsapi_params（需求表 #4）
	PayModeJSAPI = "jsapi"
	// PayModeOAuth 还要先做网页授权（JSAPI 拿付款人标识）：整页跳 pay_url，授权完回到发起页，
	// 带着回跳地址里的 code / auth_code 再调一次付款接口。这一步没有建支付单（payment_no 为空）。
	PayModeOAuth = "oauth"
	// PayModeOpenInBrowser 这个场景里付不了、要换到系统浏览器：微信里拿到的是支付宝的跳转类产品
	// （电脑网站 / 手机网站支付），微信会把支付宝页面拦下来。不建支付单，提示在 instructions，
	// 前端显示「点右上角在浏览器打开」，客户在浏览器里重新点付款（需求表 #4）。
	PayModeOpenInBrowser = "open_in_browser"
)

// Presentation 推导前端展示方式与二维码内容。
//
// 插件填了 Mode 就以它为准（二维码内容仍取 QRContent）。否则按结果的形状推（插件不用各自声明，外部插件同样适用）：
//   - Manual → manual，二维码内容取 QRContent（可空）；
//   - PayURL 是 http(s) 绝对地址 → redirect（浏览器能直接打开的才叫跳转）；
//   - 否则有 QRContent → qrcode；
//   - 否则 PayURL 是 weixin:// 之类的非 http 内容 → qrcode，二维码内容就是它；
//   - 什么都没有 → 空串（调用方按老逻辑处理）。
func (r *PaymentResult) Presentation() (mode, qrContent string) {
	if r == nil {
		return "", ""
	}
	payURL := strings.TrimSpace(r.PayURL)
	qr := strings.TrimSpace(r.QRContent)
	if m := strings.TrimSpace(r.Mode); m != "" {
		if m == PayModeQRCode && qr == "" {
			qr = payURL
		}
		if m != PayModeQRCode && m != PayModeManual {
			qr = ""
		}
		return m, qr
	}
	switch {
	case r.Manual:
		return PayModeManual, qr
	case isBrowserURL(payURL):
		return PayModeRedirect, ""
	case qr != "":
		return PayModeQRCode, qr
	case payURL != "":
		return PayModeQRCode, payURL
	}
	return "", ""
}

// isBrowserURL 是否是浏览器能整页打开的 http(s) 绝对地址。
func isBrowserURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// CallbackData 异步回调原始数据（不同网关形态不同，用通用容器承载）。
type CallbackData struct {
	Form   map[string][]string // 表单参数（支付宝）
	Header map[string][]string // 请求头（微信验签需要）
	Body   []byte              // 原始 body（微信 JSON）
}

// PaymentNotify 回调解析后的结构化结果。
type PaymentNotify struct {
	OutTradeNo     string // 商户支付单号
	GatewayTradeNo string // 网关交易号
	TotalAmount    string // 网关侧金额（元），须与本地支付单核对
	Paid           bool   // 是否已支付成功

	// MerchantAppID / MerchantID 是回调声明的收款方身份
	// （支付宝 app_id / auth_app_id 与 seller_id；微信 appid 与 mchid）。
	//
	// 验签只证明"这条回调确实由网关签发"，不证明"收款方是我们"：证书模式下
	// 校验的是网关证书链，另一商户的合法回调同样签得过。插件已按各自配置做了
	// 拒绝（见各 VerifyCallback），这两个字段带上来是为了让业务层能落日志、
	// 排查时看得见对方身份，而不是把校验责任推给调用方。
	MerchantAppID string
	MerchantID    string
}

// RefundRequest 退款入参。
type RefundRequest struct {
	OutTradeNo  string // 原支付的商户单号
	RefundNo    string // 退款单号（幂等键）
	Amount      string // 退款金额（元）
	TotalAmount string // 原支付总额（元，部分网关退款必填）
	Reason      string
}

// AmountVerifier 由「回调金额不是人民币记账额」的渠道选配实现（USDT 等）。
//
// 通用回调路径拿 PaymentNotify.TotalAmount 直接和本地支付单金额比对，
// 对按汇率折算成数字货币数量的渠道这个比较无意义；但完全不比又等于
// 「监听服务说到账了就到账了」，到账数量少一位也照样开通。
// 实现本接口的插件自己回答「这笔回调声明的到账数量，够不够这张本地支付单」。
type AmountVerifier interface {
	// VerifyAmount 校验回调声明的到账金额是否覆盖本地支付单。
	// localAmount 是支付单的人民币记账金额，notifiedAmount 是回调声明的渠道侧金额。
	VerifyAmount(ctx context.Context, outTradeNo, localAmount, notifiedAmount string) error
}

// PaymentQueryResult 查单结果。
type PaymentQueryResult struct {
	GatewayTradeNo string
	Paid           bool
	TotalAmount    string // 网关侧金额（元）
}

// ErrTradeNotExist 查单时网关明说「没有这笔交易」（支付宝 ACQ.TRADE_NOT_EXIST、微信 ORDER_NOT_EXIST）：
// 客户还没打开过付款页、没扫过码，这笔一定没付。插件查单时用 %w 包上它返回；
// 订单服务换渠道前查旧单、补单接口据此当「没付」处理，不当成「查不清」（2.6.3.1 A1、A3）。
// 网络错误、网关别的报错照旧是查不清。
var ErrTradeNotExist = errors.New("网关没有这笔交易")

// QueryCapability 支付插件能不能真的向网关查单（可选接口，没实现的当作能查）。
//
// 外部插件没声明 query 能力时 Query 照旧回「没付」（补单接口靠它保持原来的应答），但那只是「不知道」：
// 订单服务要拿查单结果决定关单、换单时，先看这个，不能查就当状态不清楚处理（cr-1210 pay-01）。
type QueryCapability interface {
	CanQuery() bool
}

// ManualRefund 支付插件的退款是不是「只登记、不打款」（可选接口，没实现的当作渠道会自己把钱退回去）。
//
// 对公转账、USDT、易支付没有退款接口，外部插件也可能没声明 refund 能力：审批通过以后钱不会自己出去，
// 要管理员到银行 / 钱包 / 渠道后台打款。主程序据此把默认退款方式改成退到余额，选了原路退回的明确提示要自己打款。
type ManualRefund interface {
	RefundIsManual() bool
}

// RefundIsManual 这个支付插件的原路退回要不要管理员自己打款。
func RefundIsManual(p PaymentPlugin) bool {
	m, ok := p.(ManualRefund)
	return ok && m.RefundIsManual()
}
