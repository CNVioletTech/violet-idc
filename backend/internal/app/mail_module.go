package app

// 企业邮箱业务模块：路由、迁移实体、定时任务、邮箱服务商插件全在这一个文件里挂。
// 开关：APP_MODULE_MAIL_ENABLED（默认 true）。
//
// 2.6.3.0 起在开源核心里，不再按版本剔除（community 编译标签已废弃）；西部数码是收费插件，带 paidplugins 标签。
// 这个模块涉及的文件——
//
//	internal/app/mail_module.go              本文件（路由 / 实体 / 任务 / 插件包导入）
//	internal/app/mail_domain_bridge.go       与域名业务的桥（一键加解析）
//	internal/app/westcn_plugin.go            西部数码插件导入（它同时是注册商，见文件头）
//	tools/seed/seedmenu/mail.go              后台权限点
//	biz/service/mail_service/*.go            业务（含购物车行、履约器、通知事件、产品线、全局搜索）
//	biz/handler/mail/*.go
//	biz/model/entity/mail.entity.go          五张表的实体
//	plugins/mailprovider/*.go                测试服务商 mail_mock + 外部 HTTP 插件适配器
//	plugins/westcn/*.go                      西部数码（注册商 + 企业邮局，收费插件）
//	pkg/code/mail.go                         错误码 72400–72599（留着也无妨，只是常量）
//
// 和别的模块共用的：pkg/plugin/mailprovider.go（插件类型与驱动接口，类型声明不带业务）、
// pkg/upstreamtask（任务运行器公共部分）、order_service 的 SetExtFulfillment（域名也在用）、
// i18n 里 notice.mail_* 与 724xx/725xx 文案。

import (
	mailhandler "Printf/backend_template/biz/handler/mail"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/mail_service"
	"Printf/backend_template/internal/config"

	// 邮箱服务商插件（mock + 外部 HTTP 插件适配器）
	_ "Printf/backend_template/plugins/mailprovider"

	"github.com/cloudwego/hertz/pkg/app/server"
)

func mailEnabled(cfg *config.Config) bool { return cfg == nil || cfg.Module.Mail.Enabled }

func init() {
	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("business.mail", mailEnabled, registerMailRoutes),
		entities: entity.MailMigrationEntities(),
		enabled:  mailEnabled,
		jobs:     func(rt *Runtime) []string { return mail_service.RegisterJobs(rt.CronScheduler) },
	})
}

func registerMailRoutes(r *server.Hertz) {
	// ---- 访客也能用 ----（产品线是否可用走 GET /api/v1/product-lines 的 key=mail）
	pub := r.Group("/api/v1/mail", middleware.JWTAuthOptional(), middleware.TenantResolver())
	pub.GET("/editions", mailhandler.Editions)
	pub.GET("/quote", mailhandler.Quote)

	// ---- 客户端 ----
	u := r.Group("/api/v1/mail", middleware.JWTAuth(), middleware.TenantResolver())
	u.GET("/overview", mailhandler.Overview)
	u.POST("/cart", mailhandler.AddToCart)
	u.POST("/renew", middleware.TenantActive(), mailhandler.Renew)
	u.PUT("/auto-renew", mailhandler.SetAutoRenew)
	u.GET("/tasks", mailhandler.Tasks)
	u.GET("/orders", mailhandler.Orders)
	u.GET("/orders/:order_id", mailhandler.GetOrder)
	u.GET("/mailboxes", mailhandler.ListMailboxes)
	u.GET("/mailboxes/:id", mailhandler.GetMailbox)
	u.GET("/mailboxes/:id/domain-check", mailhandler.DomainCheck)
	u.PUT("/mailboxes/:id/domain", mailhandler.BindDomain)
	u.POST("/mailboxes/:id/reset-password", mailhandler.ResetPassword)
	u.GET("/mailboxes/:id/dns", mailhandler.GetDNS)
	u.POST("/mailboxes/:id/dns/apply", mailhandler.ApplyDNS)
	u.GET("/mailboxes/:id/quote", mailhandler.MailboxQuote)
	u.POST("/mailboxes/:id/add-users", middleware.TenantActive(), mailhandler.AddUsers)
	u.POST("/mailboxes/:id/upgrade", middleware.TenantActive(), mailhandler.Upgrade)
	u.GET("/mailboxes/:id/tasks", mailhandler.MailboxTasks)

	// ---- 管理端 ----
	a := r.Group("/api/v1/admin/mail", middleware.AdminJWTAuth())
	a.GET("/providers", mailhandler.AdminProviders)
	a.GET("/settings", mailhandler.AdminGetSettings)
	a.PUT("/settings", mailhandler.AdminSaveSettings)
	a.GET("/editions", mailhandler.AdminEditions)
	a.POST("/editions/sync", mailhandler.AdminSyncEditions)
	a.POST("/editions/batch-enable", mailhandler.AdminBatchEnableEditions)
	a.PUT("/editions/:id", mailhandler.AdminUpdateEdition)
	a.DELETE("/editions/:id", mailhandler.AdminDeleteEdition)
	a.GET("/mailboxes", mailhandler.AdminMailboxes)
	a.GET("/mailboxes/:id", mailhandler.AdminGetMailbox)
	a.POST("/mailboxes/:id/sync", mailhandler.AdminSyncMailbox)
	a.GET("/orders", mailhandler.AdminOrders)
	a.GET("/orders/:order_id", mailhandler.AdminGetOrder)
	a.GET("/tasks", mailhandler.AdminTasks)
	a.POST("/tasks/:id/retry", mailhandler.AdminRetryTask)
	a.POST("/tasks/:id/cancel", mailhandler.AdminCancelTask)
}
