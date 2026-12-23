package code

// Order 订单错误码 60700-60799
//
// 注: 部分常量已在其他模块定义, 这里复用以避免重复声明:
//   - OrderNotFound / OrderAlreadyPaid / OrderCancelled (pay.go 110001-110099)
//   - PricingPlanNotFound (pricing.go 60301)
//   - CouponNotApplicable (coupon.go 61016)
const (
	OrderSuccess       = 60700 // 操作成功
	OrderCreateFailed  = 60701 // 创建订单失败
	OrderUpdateFailed  = 60702 // 更新订单失败
	OrderDeleteFailed  = 60703 // 删除订单失败
	OrderAlreadyExists = 60705 // 订单已存在
	OrderInvalidStatus = 60706 // 订单状态不允许该操作
	OrderExpired       = 60708 // 订单已过期
	OrderPayFailed     = 60710 // 支付订单失败
	OrderCancelFailed  = 60711 // 取消订单失败
	// OrderPrevPaymentPending 换付款方式（或改用余额付）时，本单在别的渠道上还有一笔没确认的付款：
	// 向那个渠道查单查不清（网络错误、网关报错、插件停用或配置坏了）。不让换，免得客户已经付了的那笔被关掉、
	// 又在新渠道再付一次（2.6.3.1 A1）。客户稍后再试，或继续用原来的方式付款。
	OrderPrevPaymentPending = 60712
	OrderInstanceChanged    = 60713 // 续费单、升配单开好以后，机器的配置、价格或到期日变了，按旧情况算的价不能再付
	OrderInstanceBusy       = 60714 // 同一台机器刚付的另一张续费单、升配单还没办完，稍后再付

	// 订单类型与明细
	InvalidOrderType    = 60720 // 无效的订单类型
	EmptyOrderItems     = 60721 // 订单明细为空
	InvalidProductId    = 60722 // 无效的商品ID
	ProductNotAvailable = 60723 // 商品不可购买
	InvalidDomainId     = 60724 // 无效的资源域ID

	// 优惠券
	CouponInvalidForOrder = 60730 // 优惠券不可用于该订单

	// 用户身份
	OrderUserIdentityMissing = 60750 // 用户身份缺失

	// 管理端代客下单 / 编辑待支付订单
	OrderTenantNotFound    = 60751 // 租户不存在
	OrderTenantUnavailable = 60752 // 租户已注销，不能为其下单
	OrderAdjustHeldBalance = 60753 // 订单已有余额抵扣，请先取消订单再调整
	OrderPayableNegative   = 60754 // 调整后的应付金额不能为负
	OrderAdjustNothing     = 60755 // 没有可调整的内容（金额与周期都没变）

	OrderAdjustCycleNotAllowed = 60756 // 续费单、升降配单不能换付款周期

	// 开放供货 API 风控（仅对携带 API Key 的下单生效）
	OpenApiProductNotAllowed   = 60760 // 该密钥无权购买此商品
	OpenApiOrderAmountExceeded = 60761 // 超出单笔订单金额上限
	OpenApiDailyLimitExceeded  = 60762 // 超出当日下单金额上限
)
