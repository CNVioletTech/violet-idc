package seedmenu

// consoleMenus 新控制台配套接口的后台权限点（2026-12，internal/app/console_modules.go）：
// 产品线、工单附件。全局搜索与附件限制查询免权限点（见 middleware.adminAuthWhitelist）。
var consoleMenus = []Menu{
	{Title: "产品线-查看", Path: "/api/v1/admin/product-lines", Authority: "admin:product-lines:get"},
	{Title: "产品线-表单选项", Path: "/api/v1/admin/product-lines/options", Authority: "admin:product-lines:options:get"},
	{Title: "产品线-新增", Path: "/api/v1/admin/product-lines", Authority: "admin:product-lines:post"},
	{Title: "产品线-修改", Path: "/api/v1/admin/product-lines/:key", Authority: "admin:product-lines::put"},
	{Title: "产品线-删除", Path: "/api/v1/admin/product-lines/:key", Authority: "admin:product-lines::delete"},
	{Title: "产品线-改渠道归属", Path: "/api/v1/admin/product-lines/channels/:resource_type_id", Authority: "admin:product-lines:channels::put"},
	{Title: "工单附件-上传", Path: "/api/v1/admin/ticket-attachments", Authority: "admin:ticket-attachments:post"},
	{Title: "工单附件-下载", Path: "/api/v1/admin/ticket-attachments/:id", Authority: "admin:ticket-attachments::get"},
	{Title: "工单附件-下载链接", Path: "/api/v1/admin/ticket-attachments/:id/link", Authority: "admin:ticket-attachments::link:get"},
	{Title: "工单附件-查看设置", Path: "/api/v1/admin/ticket-attachments/settings", Authority: "admin:ticket-attachments:settings:get"},
	{Title: "工单附件-修改设置", Path: "/api/v1/admin/ticket-attachments/settings", Authority: "admin:ticket-attachments:settings:put"},
}
