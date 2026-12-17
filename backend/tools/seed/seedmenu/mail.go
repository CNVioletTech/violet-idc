package seedmenu

// mail 企业邮箱（biz/handler/mail，模块 business.mail）。
// 单独一个文件、在 init 里并进 optionalMenus，跟着企业邮箱模块走。
// 「重试 / 取消挂起任务」单独授权：能看任务 ≠ 能动钱。
var mail = []Menu{
	{Title: "企业邮箱-服务商列表", Path: "/api/v1/admin/mail/providers", Authority: "admin:mail:providers:get"},
	{Title: "企业邮箱-业务设置查看", Path: "/api/v1/admin/mail/settings", Authority: "admin:mail:settings:get"},
	{Title: "企业邮箱-业务设置修改", Path: "/api/v1/admin/mail/settings", Authority: "admin:mail:settings:put"},
	{Title: "企业邮箱-版本与价格查看", Path: "/api/v1/admin/mail/editions", Authority: "admin:mail:editions:get"},
	{Title: "企业邮箱-同步上游版本与价格", Path: "/api/v1/admin/mail/editions/sync", Authority: "admin:mail:editions:sync:post"},
	{Title: "企业邮箱-版本批量上下架", Path: "/api/v1/admin/mail/editions/batch-enable", Authority: "admin:mail:editions:batch-enable:post"},
	{Title: "企业邮箱-版本改价", Path: "/api/v1/admin/mail/editions/:id", Authority: "admin:mail:editions::put"},
	{Title: "企业邮箱-版本删除", Path: "/api/v1/admin/mail/editions/:id", Authority: "admin:mail:editions::delete"},
	{Title: "企业邮箱-全部邮箱", Path: "/api/v1/admin/mail/mailboxes", Authority: "admin:mail:mailboxes:get"},
	{Title: "企业邮箱-邮箱详情", Path: "/api/v1/admin/mail/mailboxes/:id", Authority: "admin:mail:mailboxes::get"},
	{Title: "企业邮箱-同步邮箱状态", Path: "/api/v1/admin/mail/mailboxes/:id/sync", Authority: "admin:mail:mailboxes::sync:post"},
	{Title: "企业邮箱-邮箱订单", Path: "/api/v1/admin/mail/orders", Authority: "admin:mail:orders:get"},
	{Title: "企业邮箱-邮箱订单详情", Path: "/api/v1/admin/mail/orders/:order_id", Authority: "admin:mail:orders::get"},
	{Title: "企业邮箱-上游任务", Path: "/api/v1/admin/mail/tasks", Authority: "admin:mail:tasks:get"},
	{Title: "企业邮箱-挂起任务重试", Path: "/api/v1/admin/mail/tasks/:id/retry", Authority: "admin:mail:tasks::retry:post"},
	{Title: "企业邮箱-挂起任务取消并退款", Path: "/api/v1/admin/mail/tasks/:id/cancel", Authority: "admin:mail:tasks::cancel:post"},
}

func init() { optionalMenus = append(optionalMenus, mail...) }
