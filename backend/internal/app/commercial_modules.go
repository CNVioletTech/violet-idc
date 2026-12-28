package app

// 访问密钥放开、客户自助实例过户。
//
// 2.6.2.0 及以前只有商业版有，2.6.3.0 起在开源核心里，不再按版本剔除（community 编译标签已废弃）。
// 路由、迁移实体、定时任务、对核心中间件的钩子、站点开关、通知事件全部收在这里登记
// （registerOptionalModule，见 optional_modules.go）。文件名里的 commercial 是历史叫法。
//
// 涉及的文件——
//
//	internal/app/commercial_modules.go           本文件（路由 / 实体 / 任务 / 钩子 / 站点开关）
//	tools/seed/seedmenu/commercial.go             后台权限点
//	biz/service/accesskey_service/*.go            访问密钥
//	biz/handler/accesskey/*.go
//	biz/service/transfer_service/*.go             实例过户（含通知事件登记）
//	biz/handler/instancetransfer/*.go
//	biz/model/entity/api_key_policy.entity.go     两张表的实体
//	biz/model/entity/instance_transfer.entity.go
//
// 两个模块用 APP_MODULE_ACCESS_KEY_ENABLED / APP_MODULE_INSTANCE_TRANSFER_ENABLED 关掉时：ApiKeyAuth 没有策略钩子，只认已审核代理商的 ak_ 密钥、控制台的 ck_ 密钥一律拒绝；
// 过户的站点开关不再出现在站点信息里。tenant_audit_logs（客户侧操作记录）是公共能力，不受影响。

import (
	"Printf/backend_template/biz/handler/accesskey"
	"Printf/backend_template/biz/handler/autorenew"
	"Printf/backend_template/biz/handler/instancetransfer"
	"Printf/backend_template/biz/handler/sitecms"
	"Printf/backend_template/biz/handler/vmops"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/accesskey_service"
	"Printf/backend_template/biz/service/transfer_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/cloudwego/hertz/pkg/app/server"
)

func accessKeyEnabled(cfg *config.Config) bool { return cfg == nil || cfg.Module.AccessKey.Enabled }

func instanceTransferEnabled(cfg *config.Config) bool {
	return cfg == nil || cfg.Module.InstanceTransfer.Enabled
}

func init() {
	// 后台「站点信息 › 功能开关」里的过户开关；控制台从 /api/v1/site/bootstrap 读同一个键
	sitecms.RegisterDefaultConfig(transfer_service.SiteKeyEnabled, "实例过户", "bool", "features", 60, "true")

	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("commercial.access-key", accessKeyEnabled, registerAccessKey),
		entities: []migrate.Entity{&entity.ApiKeyPolicy{}},
		enabled:  accessKeyEnabled,
	})
	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("commercial.instance-transfer", instanceTransferEnabled, registerInstanceTransfer),
		entities: []migrate.Entity{&entity.InstanceTransfer{}},
		enabled:  instanceTransferEnabled,
		jobs:     func(rt *Runtime) []string { return transfer_service.RegisterJobs(rt.CronScheduler) },
	})
}

// registerAccessKey 客户访问密钥（APP_MODULE_ACCESS_KEY_ENABLED）。
//
// 装上策略钩子后，非代理商客户的密钥也能调 /api/open/v1；每次调用按密钥的
// 权限范围、来源 IP、创建人当前角色放行（见 accesskey_service.Guard）。
func registerAccessKey(r *server.Hertz) {
	accesskey_service.Install()

	u := r.Group("/api/v1/access-keys", middleware.JWTAuth(), middleware.TenantResolver())
	u.GET("", accesskey.List)
	u.POST("", accesskey.Create)
	u.GET("/logs", accesskey.Logs)
	u.PUT("/:id", accesskey.Update)
	u.POST("/:id/enable", accesskey.Enable)
	u.POST("/:id/disable", accesskey.Disable)
	u.POST("/:id/reset-secret", accesskey.ResetSecret)
	u.DELETE("/:id", accesskey.Delete)

	a := r.Group("/api/v1/admin/access-keys", middleware.AdminJWTAuth())
	a.GET("", accesskey.AdminList)
	a.GET("/logs", accesskey.AdminLogs)
	a.GET("/settings", accesskey.AdminGetSettings)
	a.PUT("/settings", accesskey.AdminSaveSettings)
	a.POST("/:id/enable", accesskey.AdminEnable)
	a.POST("/:id/disable", accesskey.AdminDisable)

	// 开放 API 补的资源管理接口（「管理资源」范围）与自动续费开关（「交易」范围）。
	// 与 common_routes.go 里的供货接口同一条鉴权链：调用日志 → 验签 → 租户；
	// 所需范围登记在 accesskey_service.RequiredScopes，未登记的写接口默认要 manage+trade。
	open := r.Group("/api/open/v1/instances",
		middleware.ApiCallLog(), middleware.ApiKeyAuth(), middleware.TenantResolver(),
		accesskey.OpenAPIActor(), vmops.ActionLog(entity.ActorOpenAPI))
	open.GET("/:id/remote-status", vmops.RemoteStatus)
	open.POST("/:id/power", vmops.Power)
	open.GET("/:id/os-images", vmops.OSImages)
	open.POST("/:id/reinstall", vmops.Reinstall)
	open.POST("/:id/reset-password", vmops.ResetPassword)
	// 下级 Smart 站要的（#127）：这台机器支持什么、IP 和登录信息、开控制台。
	// 开控制台等于拿到机器的本地终端，做成写接口：GET 只要「只读」范围就能调
	open.GET("/:id/capabilities", vmops.OpenCapabilities)
	open.GET("/:id/host", vmops.OpenHost)
	open.POST("/:id/console", vmops.Console)
	open.GET("/:id/snapshots", vmops.Snapshots)
	open.POST("/:id/snapshots", vmops.CreateSnapshot)
	open.DELETE("/:id/snapshots/:name", vmops.DeleteSnapshot)
	open.POST("/:id/snapshots/:name/rollback", vmops.RollbackSnapshot)
	open.PUT("/:id/auto-renew", middleware.TenantActive(), autorenew.Set)
}

// registerInstanceTransfer 客户自助实例过户（APP_MODULE_INSTANCE_TRANSFER_ENABLED）。
// 站点开关 features.instance_transfer 关掉时接口照样注册，但发起/接受一律拒绝。
func registerInstanceTransfer(r *server.Hertz) {
	u := r.Group("/api/v1/instance-transfers", middleware.JWTAuth(), middleware.TenantResolver())
	u.GET("/check", instancetransfer.Check)
	u.POST("", instancetransfer.Create)
	u.GET("/outgoing", instancetransfer.ListOutgoing)
	u.GET("/incoming", instancetransfer.ListIncoming)
	u.GET("/:id", instancetransfer.Get)
	u.POST("/:id/cancel", instancetransfer.Cancel)
	u.POST("/:id/accept", middleware.TenantActive(), instancetransfer.Accept)
	u.POST("/:id/reject", instancetransfer.Reject)

	a := r.Group("/api/v1/admin/instance-transfers", middleware.AdminJWTAuth())
	a.GET("", instancetransfer.AdminList)
	a.GET("/settings", instancetransfer.AdminGetSettings)
	a.PUT("/settings", instancetransfer.AdminSaveSettings)
	a.GET("/:id", instancetransfer.AdminGet)
	a.POST("/:id/cancel", instancetransfer.AdminCancel)
}
