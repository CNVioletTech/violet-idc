package app

// 域名业务模块：路由、迁移实体、定时任务、注册商插件全在这一个文件里挂。
// 2.6.3.0 起在开源核心里，不再按版本剔除（community 编译标签已废弃，scripts/check-oss-core.sh 会拦）。
// 相关代码：本文件、biz/service/domain_service、biz/handler/domain、plugins/registrar、biz/model/entity/domain.entity.go。
// 站点不要这块时用开关关掉：APP_MODULE_DOMAIN_ENABLED（默认 true）。

import (
	domainhandler "Printf/backend_template/biz/handler/domain"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/domain_service"
	"Printf/backend_template/internal/config"

	// 注册商插件（mock + 外部 HTTP 插件适配器）
	_ "Printf/backend_template/plugins/registrar"

	"github.com/cloudwego/hertz/pkg/app/server"
)

func domainEnabled(cfg *config.Config) bool { return cfg == nil || cfg.Module.Domain.Enabled }

func init() {
	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("business.domain", domainEnabled, registerDomainRoutes),
		entities: entity.DomainMigrationEntities(),
		enabled:  domainEnabled,
		jobs:     func(rt *Runtime) []string { return domain_service.RegisterJobs(rt.CronScheduler) },
	})
}

func registerDomainRoutes(r *server.Hertz) {
	// ---- 访客也能用 ----
	pub := r.Group("/api/v1/domain", middleware.JWTAuthOptional(), middleware.TenantResolver())
	pub.GET("/availability", domainhandler.Availability)
	pub.GET("/suffixes", domainhandler.Suffixes)
	pub.POST("/check", domainhandler.Check)

	// ---- 客户端 ----
	u := r.Group("/api/v1/domain", middleware.JWTAuth(), middleware.TenantResolver())
	u.GET("/overview", domainhandler.Overview)
	u.GET("/search", domainhandler.Search)
	u.GET("/tasks", domainhandler.Tasks)
	u.GET("/orders", domainhandler.Orders)
	u.GET("/orders/:order_id", domainhandler.GetOrder)
	u.POST("/cart", domainhandler.AddToCart)
	u.POST("/transfer", domainhandler.Transfer)
	u.POST("/renew", middleware.TenantActive(), domainhandler.Renew)
	u.PUT("/auto-renew", domainhandler.SetAutoRenew)
	u.PUT("/nameservers", domainhandler.SetNameServers)
	u.GET("/contacts", domainhandler.ListContacts)
	u.POST("/contacts", domainhandler.CreateContact)
	u.GET("/contacts/:id", domainhandler.GetContact)
	u.PUT("/contacts/:id", domainhandler.UpdateContact)
	u.DELETE("/contacts/:id", domainhandler.DeleteContact)
	u.POST("/contacts/:id/submit", domainhandler.SubmitContact)
	u.POST("/contacts/:id/refresh", domainhandler.RefreshContact)

	d := r.Group("/api/v1/domains", middleware.JWTAuth(), middleware.TenantResolver())
	d.GET("", domainhandler.ListDomains)
	d.GET("/:id", domainhandler.GetDomain)
	d.GET("/:id/tasks", domainhandler.DomainTasks)
	d.PUT("/:id/contact", domainhandler.ChangeContact)
	d.GET("/:id/auth-code", domainhandler.AuthCode)
	d.PUT("/:id/lock", domainhandler.SetLock)
	d.GET("/:id/redeem-quote", domainhandler.RedeemQuote)
	d.POST("/:id/redeem", middleware.TenantActive(), domainhandler.Redeem)
	d.GET("/:id/records", domainhandler.ListRecords)
	d.POST("/:id/records", domainhandler.AddRecord)
	d.PUT("/:id/records/:rid", domainhandler.UpdateRecord)
	d.DELETE("/:id/records/:rid", domainhandler.DeleteRecord)

	// ---- 管理端 ----
	a := r.Group("/api/v1/admin/domain", middleware.AdminJWTAuth())
	a.GET("/registrars", domainhandler.AdminRegistrars)
	a.GET("/registrars/:name/consent", domainhandler.AdminConsent)
	a.POST("/registrars/:name/consent", domainhandler.AdminConfirmConsent)
	a.GET("/settings", domainhandler.AdminGetSettings)
	a.PUT("/settings", domainhandler.AdminSaveSettings)
	a.GET("/suffixes", domainhandler.AdminSuffixes)
	a.POST("/suffixes", domainhandler.AdminCreateSuffix)
	a.POST("/suffixes/sync", domainhandler.AdminSyncSuffixes)
	a.POST("/suffixes/batch-enable", domainhandler.AdminBatchEnableSuffixes)
	a.PUT("/suffixes/:id", domainhandler.AdminUpdateSuffix)
	a.DELETE("/suffixes/:id", domainhandler.AdminDeleteSuffix)
	a.GET("/domains", domainhandler.AdminDomains)
	a.GET("/domains/:id", domainhandler.AdminGetDomain)
	a.POST("/domains/:id/sync", domainhandler.AdminSyncDomain)
	a.GET("/orders", domainhandler.AdminOrders)
	a.GET("/orders/:order_id", domainhandler.AdminGetOrder)
	a.GET("/tasks", domainhandler.AdminTasks)
	a.POST("/tasks/:id/retry", domainhandler.AdminRetryTask)
	a.POST("/tasks/:id/cancel", domainhandler.AdminCancelTask)
	a.GET("/contacts", domainhandler.AdminContacts)
	a.GET("/contacts/:id", domainhandler.AdminGetContact)
	a.POST("/contacts/:id/refresh", domainhandler.AdminRefreshContact)
}
