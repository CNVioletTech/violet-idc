package code

// Payment 支付相关错误码 100001-100999
const (
	PaymentSuccess             = 100001 // 支付成功
	PaymentFailed              = 100002 // 支付失败
	PaymentPending             = 100003 // 支付处理中
	PaymentCancelled           = 100004 // 支付已取消
	PaymentRefundSuccess       = 100005 // 退款成功
	PaymentRefundFailed        = 100006 // 退款失败
	PaymentInsufficientBalance = 100007 // 余额不足
)

// Order 订单相关错误码 110001-110999
const (
	OrderCreated      = 110001 // 订单创建成功
	OrderUpdated      = 110002 // 订单更新成功
	OrderCancelled    = 110003 // 订单已取消
	OrderCompleted    = 110004 // 订单已完成
	OrderNotFound     = 110005 // 订单不存在
	OrderCannotCancel = 110006 // 订单状态不允许取消
	OrderAlreadyPaid  = 110007 // 订单已支付
)
