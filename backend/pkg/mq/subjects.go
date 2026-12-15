package mq

// 预定义消息主题
const (
	SubjectNotificationSend = "notification.send" // 异步发送通知
	SubjectOperationLog     = "operation.log"     // 异步写操作日志
	SubjectCronDispatch     = "cron.dispatch"     // 定时任务分发

	// 计费领域事件 (architecture.md §6.13)
	SubjectOrderCreated      = "order.created"       // 订单创建
	SubjectOrderPaid         = "order.paid"          // 订单支付成功 → 触发资源开通
	SubjectServiceActivated  = "service.activated"   // 服务实例开通/变配完成
	SubjectServiceSuspended  = "service.suspended"   // 服务因欠费暂停
	SubjectServiceExpiring   = "service.expiring"    // 服务即将到期（续费提醒）
	SubjectInvoiceGenerated  = "invoice.generated"   // 账单生成
	SubjectInvoiceOverdue    = "invoice.overdue"     // 账单逾期
	SubjectAccountLowBalance = "account.low_balance" // 余额不足预警

	// SubjectServiceAutoRenewFailed 自动续费扣款失败（余额不够），每台每个周期只发一次（#116）
	SubjectServiceAutoRenewFailed = "service.auto_renew_failed"
)
