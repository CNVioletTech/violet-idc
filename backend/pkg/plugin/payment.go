package plugin

import "context"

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
}

// PaymentResult 发起支付的结果。
type PaymentResult struct {
	// PayURL 支付跳转链接或二维码承载内容（前端可渲染成二维码）。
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
