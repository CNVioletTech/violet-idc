package code

// PaymentGateway 线下/数字货币收款确认错误码 66600-66699（阶段 C）
const (
	PaymentConfirmFailed       = 66601 // 确认收款失败
	PaymentVoucherRequired     = 66602 // 请上传付款凭证
	PaymentVoucherLocked       = 66603 // 这笔付款已经在审核中，不能再更换付款凭证
	PaymentUserIdentityMissing = 66690 // 用户身份缺失
)
