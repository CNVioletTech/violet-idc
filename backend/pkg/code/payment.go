package code

// Payment 支付/退款/交易流水模块错误码 60800-60899
// 注意: pay.go 中已使用 100001+ 段位的 PaymentSuccess/PaymentFailed 等通用名称，
// 故本模块统一使用 PaymentMod / RefundMod / TransactionMod 前缀以避免符号冲突。
const (
	// ---- 支付 ----
	PaymentModSuccess          = 60800 // 支付操作成功
	PaymentModCreateFailed     = 60801 // 创建支付记录失败
	PaymentModUpdateFailed     = 60802 // 更新支付记录失败
	PaymentModDeleteFailed     = 60803 // 删除支付记录失败
	PaymentModNotFound         = 60804 // 支付记录不存在
	PaymentModAlreadyExists    = 60805 // 支付记录已存在
	PaymentModInvalidStatus    = 60806 // 支付状态异常
	PaymentModFailed           = 60807 // 支付失败
	PaymentModPending          = 60808 // 支付处理中
	PaymentModCancelled        = 60809 // 支付已取消
	InvalidPaymentMethod       = 60810 // 无效的支付方式
	InvalidGatewayCallback     = 60811 // 无效的网关回调
	PaymentNotPaid             = 60812 // 支付尚未完成
	PaymentModAlreadyConfirmed = 60814 // 该支付单已确认（重复确认收款，未重复入账）
	PaymentGatewayCallFailed   = 60813 // 调用支付网关失败
	// PaymentAuthExpired 网页授权回来带的 code 换不到付款人标识（微信 JSAPI：code 无效 / 已用过 / 过期，
	// 或一时连不上微信）。客户重新点一次付款，会重新走一遍静默授权。充值、订单支付两个接口都用它（需求表 #4）
	PaymentAuthExpired = 60815

	// ---- 退款 ----
	RefundSuccess          = 60830 // 退款操作成功
	RefundCreateFailed     = 60831 // 创建退款失败
	RefundUpdateFailed     = 60832 // 更新退款失败
	RefundDeleteFailed     = 60833 // 删除退款失败
	RefundNotFound         = 60834 // 退款记录不存在
	RefundAlreadyExists    = 60835 // 退款记录已存在
	RefundInvalidStatus    = 60836 // 退款状态异常
	RefundFailed           = 60837 // 退款失败
	RefundAlreadyProcessed = 60838 // 退款已处理，不能重复操作
	RefundAmountExceeded   = 60839 // 退款金额超出可退金额
	RefundAmountInvalid    = 60840 // 退款金额非法
	RefundApproveFailed    = 60841 // 审批退款失败
	RefundRejectFailed     = 60842 // 拒绝退款失败
	RefundExecuteFailed    = 60843 // 执行退款失败
	RefundOrderPending     = 60844 // 所属订单尚未支付完成，不能对已抵扣的部分申请退款
	// RefundNotDuplicate 后台「退回多收的钱」只用于记成「没算进订单」的收款（重复收款、订单已取消、金额对不上……，2.6.3.1）
	RefundNotDuplicate = 60845 // 这张支付单不是多收的钱，不能用「退回多收的钱」
	// RefundForeignOriginal 外币收款的「退回多收的钱」只能退到余额：原路退回交给渠道的是本位币金额，会少退（2.6.3.1 第四轮复核 既-1 止血）
	RefundForeignOriginal = 60846 // 外币收款不能原路退回，请选退到余额
	// RefundManualPayout 是成功码：退款单已通过，但渠道没有退款接口（对公转账、USDT、易支付……），系统只登记（pay-24）
	RefundManualPayout = 60847 // 退款已通过，钱要管理员自己打给客户
	// RefundInstanceTransferred 订单的机器已经过户给别的客户，原主人不能再申请退款：钱退给原主人、机器留在新主人手里（exec-13）
	RefundInstanceTransferred = 60848

	// ---- 交易流水 ----
	TransactionRecordSuccess      = 60870 // 交易流水操作成功
	TransactionRecordCreateFailed = 60871 // 创建交易流水失败
	TransactionRecordNotFound     = 60872 // 交易流水不存在
	TransactionRecordInvalidType  = 60873 // 交易类型非法
)
