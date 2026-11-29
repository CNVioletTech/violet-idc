package code

// Billing 账单业务错误码 60900-60999
const (
	BillingSuccess        = 60900 // 账单操作成功
	BillingCreateFailed   = 60901 // 账单创建失败
	BillingUpdateFailed   = 60902 // 账单更新失败
	BillingDeleteFailed   = 60903 // 账单删除失败
	BillingNotFound       = 60904 // 账单不存在
	InvoiceNotFound       = 60905 // 账单不存在
	InvoiceAlreadyPaid    = 60906 // 账单已支付
	InvoiceVoid           = 60907 // 账单已作废
	InvoiceWriteOffFailed = 60908 // 账单核销失败
	InvoicePayFailed      = 60909 // 账单支付失败
	InvalidInvoiceStatus  = 60910 // 账单状态不允许此操作
	InvoiceAlreadyExists  = 60911 // 账单编号已存在
	InvoiceListFailed     = 60912 // 账单列表查询失败
	InvoiceVoidFailed     = 60913 // 账单作废失败
	InvoiceAdjustFailed   = 60914 // 账单调整失败
	InvoiceItemNotFound   = 60915 // 账单明细不存在
	UnsupportedPayMethod  = 60918 // 不支持的支付方式
	InvoiceTenantMismatch = 60919 // 账单不属于当前租户
)
