package seedmenu

// domain 域名业务（biz/handler/domain，模块 business.domain）。
// 单独一个文件、在 init 里并进 optionalMenus，跟着域名模块走。
// 「重试 / 取消挂起任务」「确认外部注册商证件外发」单独授权：能看任务 ≠ 能动钱和证件。
var domain = []Menu{
	{Title: "域名-注册商列表", Path: "/api/v1/admin/domain/registrars", Authority: "admin:domain:registrars:get"},
	{Title: "域名-外部注册商确认查看", Path: "/api/v1/admin/domain/registrars/:name/consent", Authority: "admin:domain:registrars::consent:get"},
	{Title: "域名-外部注册商确认证件外发", Path: "/api/v1/admin/domain/registrars/:name/consent", Authority: "admin:domain:registrars::consent:post"},
	{Title: "域名-业务设置查看", Path: "/api/v1/admin/domain/settings", Authority: "admin:domain:settings:get"},
	{Title: "域名-业务设置修改", Path: "/api/v1/admin/domain/settings", Authority: "admin:domain:settings:put"},
	{Title: "域名-后缀与价格查看", Path: "/api/v1/admin/domain/suffixes", Authority: "admin:domain:suffixes:get"},
	{Title: "域名-后缀新增", Path: "/api/v1/admin/domain/suffixes", Authority: "admin:domain:suffixes:post"},
	{Title: "域名-同步上游价格", Path: "/api/v1/admin/domain/suffixes/sync", Authority: "admin:domain:suffixes:sync:post"},
	{Title: "域名-后缀批量上下架", Path: "/api/v1/admin/domain/suffixes/batch-enable", Authority: "admin:domain:suffixes:batch-enable:post"},
	{Title: "域名-后缀改价", Path: "/api/v1/admin/domain/suffixes/:id", Authority: "admin:domain:suffixes::put"},
	{Title: "域名-后缀删除", Path: "/api/v1/admin/domain/suffixes/:id", Authority: "admin:domain:suffixes::delete"},
	{Title: "域名-全部域名", Path: "/api/v1/admin/domain/domains", Authority: "admin:domain:domains:get"},
	{Title: "域名-域名详情", Path: "/api/v1/admin/domain/domains/:id", Authority: "admin:domain:domains::get"},
	{Title: "域名-同步域名状态", Path: "/api/v1/admin/domain/domains/:id/sync", Authority: "admin:domain:domains::sync:post"},
	{Title: "域名-域名订单", Path: "/api/v1/admin/domain/orders", Authority: "admin:domain:orders:get"},
	{Title: "域名-域名订单详情", Path: "/api/v1/admin/domain/orders/:order_id", Authority: "admin:domain:orders::get"},
	{Title: "域名-上游任务", Path: "/api/v1/admin/domain/tasks", Authority: "admin:domain:tasks:get"},
	{Title: "域名-挂起任务重试", Path: "/api/v1/admin/domain/tasks/:id/retry", Authority: "admin:domain:tasks::retry:post"},
	{Title: "域名-挂起任务取消并退款", Path: "/api/v1/admin/domain/tasks/:id/cancel", Authority: "admin:domain:tasks::cancel:post"},
	{Title: "域名-信息模板审核状态", Path: "/api/v1/admin/domain/contacts", Authority: "admin:domain:contacts:get"},
	{Title: "域名-信息模板详情", Path: "/api/v1/admin/domain/contacts/:id", Authority: "admin:domain:contacts::get"},
	{Title: "域名-信息模板刷新审核", Path: "/api/v1/admin/domain/contacts/:id/refresh", Authority: "admin:domain:contacts::refresh:post"},
}

func init() { optionalMenus = append(optionalMenus, domain...) }
