package app

// 商业版独有的路由（社区版构建里由 pro_routes_community.go 换成空函数）。
//
// 这些路由原先散在 common_routes.go / builtin_modules.go 里，社区版要整块剔除，所以收到这一个文件：
// 风控、上游转售与跟随定价、实名认证、电子合同、会员等级、推广返佣、分销代理与开放供货 API、
// 渠道码、电子发票、数据迁移、魔方 V10 兼容层、资源洞察、客户健康分、经营报表。
//
// 在商业版里这里的每一条路由与拆分前**逐条相同**（同样的地址、中间件、处理函数），
// 只是注册的位置挪到了各自模块的末尾；Hertz 的路由表与注册顺序无关。
// 剔除清单与下放办法见 docs/editions.md。

import (
	adminrealrouter "Printf/backend_template/biz/router/admin_real"
	fapiaorouter "Printf/backend_template/biz/router/fapiao"
	userrealrouter "Printf/backend_template/biz/router/user_real"

	"Printf/backend_template/biz/handler/compliance"
	crmhandler "Printf/backend_template/biz/handler/crm"
	healthhandler "Printf/backend_template/biz/handler/health"
	"Printf/backend_template/biz/handler/insight"
	"Printf/backend_template/biz/handler/membership"
	migrationhandler "Printf/backend_template/biz/handler/migration"
	"Printf/backend_template/biz/handler/openapiadmin"
	orderhandler "Printf/backend_template/biz/handler/order"
	pricinghandler "Printf/backend_template/biz/handler/pricing"
	producthandler "Printf/backend_template/biz/handler/product"
	"Printf/backend_template/biz/handler/product_images"
	realnamehandler "Printf/backend_template/biz/handler/realname"
	"Printf/backend_template/biz/handler/referral"
	"Printf/backend_template/biz/handler/report"
	"Printf/backend_template/biz/handler/reseller"
	riskhandler "Printf/backend_template/biz/handler/risk"
	sihandler "Printf/backend_template/biz/handler/service_instance"
	"Printf/backend_template/biz/handler/zjmfcompat"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/migration_service"

	// 实名认证渠道插件（支付宝 / 阿里云等）
	_ "Printf/backend_template/plugins/realname"

	"github.com/cloudwego/hertz/pkg/app/server"
)

// registerProCommonRoutes 商业版在 platform.common 模块里多出来的路由。
func registerProCommonRoutes(r *server.Hertz) {
	// 合规域：电子合同（支付成功自动生成，租户在线签署）。备案申请在 common_routes.go
	compl := r.Group("/api/v1", middleware.JWTAuth(), middleware.TenantResolver())
	compl.GET("/contracts", compliance.MyContracts)
	compl.GET("/contracts/:id", compliance.MyContractDetail)
	compl.POST("/contracts/:id/sign", compliance.SignContract)
	r.GET("/api/v1/admin/contracts", middleware.AdminJWTAuth(), compliance.AdminContracts)

	// 客户详情「推广关系」页签（CRM 其余接口在 common_routes.go）
	r.GET("/api/v1/admin/tenants/:id/referral", middleware.AdminJWTAuth(), crmhandler.Referral)

	// 风控：黑名单 CRUD + 事件查询（注册/下单前置检查在 risk_service）
	adminRisk := r.Group("/api/v1/admin/risk", middleware.AdminJWTAuth())
	adminRisk.GET("/blacklists", riskhandler.ListBlacklists)
	adminRisk.POST("/blacklists", riskhandler.CreateBlacklist)
	adminRisk.DELETE("/blacklists/:id", riskhandler.DeleteBlacklist)
	adminRisk.GET("/events", riskhandler.ListEvents)

	// 转售商品：把上游商品的可选配置项拉下来建本地规格（不同步的话购买页没有配置可选）
	r.POST("/api/v1/admin/products/:id/sync-upstream-specs", middleware.AdminJWTAuth(), producthandler.SyncUpstreamSpecs)
	// 跟随上游定价：预览 / 导入 / 重同步（先看差异再确认）/ 改加价规则 / 转自定价
	r.GET("/api/v1/admin/products/upstream-preview", middleware.AdminJWTAuth(), producthandler.PreviewUpstreamProduct)
	r.POST("/api/v1/admin/products/import-upstream", middleware.AdminJWTAuth(), producthandler.ImportUpstreamProduct)
	r.POST("/api/v1/admin/products/:id/resync-upstream", middleware.AdminJWTAuth(), producthandler.ResyncUpstreamProduct)
	r.PUT("/api/v1/admin/products/:id/markup", middleware.AdminJWTAuth(), producthandler.SetFollowMarkup)
	r.POST("/api/v1/admin/products/:id/follow-off", middleware.AdminJWTAuth(), producthandler.SwitchFollowOff)
	// 渠道插件升级后要重新同步的商品（商品列表顶上的提示）+ 一键同步
	r.GET("/api/v1/admin/products/upstream-resync", middleware.AdminJWTAuth(), producthandler.ListPendingUpstreamResync)
	r.POST("/api/v1/admin/products/upstream-resync", middleware.AdminJWTAuth(), producthandler.RunPendingUpstreamResync)
	// 从上游批量导入：选接入点 → 目录 → 勾选 → 预览（后台任务）→ 导入（后台任务），前端轮询任务
	upBatch := r.Group("/api/v1/admin/products/upstream-batch", middleware.AdminJWTAuth())
	upBatch.GET("/endpoints", producthandler.ListUpstreamBatchEndpoints)
	upBatch.GET("/catalog", producthandler.GetUpstreamBatchCatalog)
	upBatch.POST("/preview", producthandler.StartUpstreamBatchPreview)
	upBatch.POST("/import", producthandler.StartUpstreamBatchImport)
	upBatch.GET("/jobs/:id", producthandler.GetUpstreamBatchJob)
	// 商品「实名要求」（2.6.0.0）：跟随 / 必须实名 / 不需要；权限沿用商品详情 / 商品更新（见 middleware.adminAuthorityAliases）
	r.GET("/api/v1/admin/products/:id/realname-policy", middleware.AdminJWTAuth(), producthandler.GetRealNamePolicy)
	r.PUT("/api/v1/admin/products/:id/realname-policy", middleware.AdminJWTAuth(), producthandler.SaveRealNamePolicy)

	// 实名认证：用户端在线核验（发起/回跳刷新/查状态）+ 管理端人工审批兜底。
	// hz 生成的 /v1/tenant/real-name（提交资料）仍在 biz/router/tenant，两者互补：
	// 提交资料那条是人工路径入口，这里是渠道插件路径 + 审批出口。
	userRealName := r.Group("/api/v1/tenant/real-name",
		middleware.JWTAuthOptional(), middleware.TenantResolver())
	userRealName.POST("/certify", realnamehandler.Start)
	userRealName.POST("/refresh", realnamehandler.Refresh)
	userRealName.GET("/status", realnamehandler.Status)
	// 管理端审批：必须挂管理员 JWT（独立密钥），别依赖 hz 中间件桩
	adminRealName := r.Group("/api/v1/admin/real-name", middleware.AdminJWTAuth())
	adminRealName.GET("/pending", realnamehandler.AdminPending)
	adminRealName.POST("/:id/approve", realnamehandler.AdminApprove)
	adminRealName.POST("/:id/reject", realnamehandler.AdminReject)
	// 调证通道：查某租户的核验流水（只含掩码）→ 查某条流水的完整证件号（写审计日志）。
	//
	// 两条路由的 authority 由 middleware.PathToAuthority 从**路由模板**推导：
	//   admin:real-name:tenants::verifications:get
	//   admin:real-name:verifications::full-cert:get   ← 独立权限点
	// 后者与 pending/approve/reject 完全独立：能审批实名 ≠ 能看客户身份证号。
	// AdminJWTAuth 的 Authorizator 会按 authority 逐请求校验（super_admin 除外），
	// 无权限时返回 HTTP 403 + code 30004（PermissionDenied），见 biz/middleware/auth_deny.go。
	adminRealName.GET("/tenants/:id/verifications", realnamehandler.AdminTenantVerifications)
	adminRealName.GET("/verifications/:id/full-cert", realnamehandler.AdminFullCert)
	// 人工提交材料那条路径的调证出口：待审列表只出掩码（见 audit.go ListPending），
	// 全量号走这条，authority 为 admin:real-name:pending::full:get —— 与
	// admin:real-name:pending:get 独立，能审批 ≠ 能看完整身份证号。
	adminRealName.GET("/pending/:tenant_id/full", realnamehandler.AdminPendingFull)
	// 「实名认证 › 全部记录」（2.6.0.0）：所有客户的实名状态（打码）；权限点 admin:real-name:records:get
	adminRealName.GET("/records", realnamehandler.AdminRecords)

	// 会员等级（管理端 CRUD + 用户端我的等级）
	adminMembership := r.Group("/api/v1/admin/membership-levels", middleware.AdminJWTAuth())
	adminMembership.GET("", membership.ListLevels)
	adminMembership.POST("", membership.CreateLevel)
	adminMembership.PUT("/:id", membership.UpdateLevel)
	adminMembership.DELETE("/:id", membership.DeleteLevel)
	// 等级的商品/分类专属折扣（会员等级与代理等级共用，kind 区分）
	adminLevelDiscounts := r.Group("/api/v1/admin/level-discounts", middleware.AdminJWTAuth())
	adminLevelDiscounts.GET("", membership.ListLevelDiscounts)
	adminLevelDiscounts.PUT("", membership.SaveLevelDiscounts)
	r.GET("/api/v1/membership/my", middleware.JWTAuthOptional(), middleware.TenantResolver(), membership.My)

	// 推广返佣（用户端 + 管理端）
	r.GET("/api/v1/referral/my", middleware.JWTAuthOptional(), middleware.TenantResolver(), referral.My)
	r.GET("/api/v1/referral/commissions", middleware.JWTAuthOptional(), middleware.TenantResolver(), referral.MyCommissions)
	// 返佣配置里的开关决定客户中心显不显示「推广返佣」（bootstrap 的 features.referral）：改完让 bootstrap 缓存失效
	adminReferral := r.Group("/api/v1/admin/referral", middleware.AdminJWTAuth(), invalidateSiteBootstrap())
	adminReferral.GET("/commissions", referral.AdminList)
	adminReferral.POST("/commissions/:id/revoke", referral.AdminRevoke)
	adminReferral.POST("/settle-now", referral.AdminSettleNow)
	adminReferral.GET("/config", referral.AdminGetConfig)
	adminReferral.PUT("/config", referral.AdminSetConfig)

	// 分销代理（用户端申请/状态/API密钥 + 管理端审批/等级）
	userReseller := r.Group("/api/v1/reseller", middleware.JWTAuthOptional(), middleware.TenantResolver())
	userReseller.POST("/apply", reseller.Apply)
	userReseller.GET("/my", reseller.My)
	userReseller.POST("/api-keys", reseller.CreateApiKey)
	userReseller.GET("/api-keys", reseller.ListApiKeys)
	userReseller.DELETE("/api-keys/:id", reseller.DeleteApiKey)
	// 事件回调：下游订阅开通/暂停/到期，不用轮询实例列表
	userReseller.POST("/webhooks", reseller.CreateWebhook)
	userReseller.GET("/webhooks", reseller.ListWebhooks)
	userReseller.DELETE("/webhooks/:id", reseller.DeleteWebhook)
	userReseller.GET("/webhooks/:id/deliveries", reseller.ListWebhookDeliveries)
	// 密钥风控自助配置与调用记录自查
	userReseller.PUT("/api-keys/:id/controls", reseller.UpdateApiKeyControls)
	userReseller.GET("/api-keys/:id/logs", reseller.ListApiCallLogs)
	userReseller.GET("/api-keys/:id/zjmf", reseller.ZjmfInfo)                     // 魔方 v10 对接信息
	userReseller.POST("/api-keys/:id/zjmf-keypair", reseller.ZjmfKeypair)         // 生成回推 RSA 密钥对（私钥只下发一次）
	userReseller.POST("/api-keys/:id/rotate-secret", reseller.RotateApiKeySecret) // 重置 secret（旧的立即失效，新的只下发一次）

	// 开放供货 API 的平台侧视图：谁在对接、调多少、成交多少、谁在撞限流
	adminOpenAPI := r.Group("/api/v1/admin/open-api", middleware.AdminJWTAuth())
	adminOpenAPI.GET("/keys", openapiadmin.ListKeys)
	adminOpenAPI.PUT("/keys/:id", openapiadmin.UpdateKeyControls)
	adminOpenAPI.GET("/logs", openapiadmin.ListCallLogs)

	// 代理商月结对账单（结算模式/授信额度挂在 adminReseller 组下，见下方）
	adminStatements := r.Group("/api/v1/admin/reseller-statements", middleware.AdminJWTAuth())
	adminStatements.GET("", openapiadmin.ListStatements)
	adminStatements.POST("/generate", openapiadmin.GenerateStatements)
	adminStatements.POST("/:id/settle", openapiadmin.SettleStatement)
	adminReseller := r.Group("/api/v1/admin/resellers", middleware.AdminJWTAuth())
	adminReseller.GET("", reseller.AdminList)
	adminReseller.POST("/:id/approve", reseller.AdminApprove)
	adminReseller.POST("/:id/reject", reseller.AdminReject)
	adminReseller.POST("/:id/disable", reseller.AdminDisable)
	// 结算模式（prepaid 预付 / credit 月结授信）与授信额度
	adminReseller.PUT("/:id/settle", openapiadmin.SetSettleMode)
	adminResellerLevels := r.Group("/api/v1/admin/reseller-levels", middleware.AdminJWTAuth())
	adminResellerLevels.GET("", reseller.AdminListLevels)
	adminResellerLevels.POST("", reseller.AdminSaveLevel)
	adminResellerLevels.DELETE("/:id", reseller.AdminDeleteLevel)

	// 开放供货 API（代理商系统对接；HMAC 签名鉴权后复用用户端 handler）。
	// TenantResolver 从 ApiKeyAuth 注入的伪 claims 解析出代理商租户，
	// 让实例续费/退订等依赖租户上下文的 handler 可复用。
	// ApiCallLog 在最外层：它要量的是整个请求的耗时和最终响应，
	// 挂在鉴权之后就量不到鉴权本身，也记不到被限流拒掉的调用。
	openAPI := r.Group("/api/open/v1",
		middleware.ApiCallLog(), middleware.ApiKeyAuth(), middleware.TenantResolver())
	openAPI.GET("/products", producthandler.ListPublicProduct)
	openAPI.GET("/products/:id", producthandler.GetPublicProduct)
	openAPI.GET("/products/:id/images", product_images.ListProductImages)
	openAPI.POST("/pricing/calculate", pricinghandler.CalculatePrice)
	// 会产生新消费的写接口挂 TenantActive：网页端的下单/支付/续费/升配都挂了这道闸，
	// 开放 API 复用同一批 handler 却没挂，冻结租户的密钥照样能下单扣款（月结授信的
	// 还能继续透支）。策略与网页端一致：能读、能退订，不能产生新消费。
	openAPI.POST("/orders", middleware.TenantActive(), orderhandler.CreateOrder)
	openAPI.GET("/orders", orderhandler.ListOrder)
	openAPI.GET("/orders/:id", orderhandler.GetOrder)
	openAPI.POST("/orders/:id/pay", middleware.TenantActive(), orderhandler.PayOrder)
	openAPI.GET("/instances", sihandler.ListServiceInstance)
	openAPI.GET("/instances/:id", sihandler.GetServiceInstance)
	// 实例操作（上下游同构转售的进货侧需要：下游退订 → 上游退订）
	openAPI.POST("/instances/:id/renew", middleware.TenantActive(), sihandler.RenewServiceInstance)
	openAPI.POST("/instances/:id/upgrade", middleware.TenantActive(), sihandler.UpgradeServiceInstance)
	openAPI.DELETE("/instances/:id", sihandler.DeleteServiceInstance)

	// 资源洞察（客户侧建议与趋势 + 平台侧运营洞察）
	userInsight := r.Group("/api/v1/insight", middleware.JWTAuthOptional(), middleware.TenantResolver())
	userInsight.GET("/advices", insight.MyAdvices)
	userInsight.POST("/advices/:id", insight.UpdateAdvice)
	userInsight.GET("/instances/:id/metrics", insight.InstanceMetrics)
	adminInsight := r.Group("/api/v1/admin/insight", middleware.AdminJWTAuth())
	adminInsight.GET("/advices", insight.AdminAdvices)
	adminInsight.GET("/summary", insight.AdminSummary)

	// 客户健康分与流失预警（管理端）
	adminHealth := r.Group("/api/v1/admin/health", middleware.AdminJWTAuth())
	adminHealth.GET("/scores", healthhandler.AdminList)
	adminHealth.GET("/summary", healthhandler.AdminSummary)
	adminHealth.GET("/tenants/:id/trend", healthhandler.AdminTrend)
	adminHealth.POST("/tenants/:id/follow-up", healthhandler.AdminFollowUp)

	// 财务报表（管理端）
	adminReports := r.Group("/api/v1/admin/reports", middleware.AdminJWTAuth())
	adminReports.GET("/summary", report.Summary)
	adminReports.GET("/trend", report.Trend)
	adminReports.GET("/mrr", report.Mrr)
	adminReports.GET("/daily", report.Daily)
	adminReports.GET("/pay-methods", report.PayMethods)
}

// registerProBillingRoutes 商业版在 business.billing 模块里多出来的路由：电子发票（hz 生成）、渠道码与平台只读 API Key。
func registerProBillingRoutes(r *server.Hertz) {
	fapiaorouter.Register(r)
	registerChannelRoutes(r)
}

// registerProInterop 商业版在 extension.interop 模块里多出来的部分：数据迁移向导与魔方 V10 上游协议兼容层。
func registerProInterop(r *server.Hertz) {
	// 登录桥：迁移来的账号第一次登录用旧哈希校验，通过后换 bcrypt（钩子本身在 migration_service init 注册）
	middleware.SetLegacyPasswordUpgrader(migration_service.UpgradeLegacyPassword)
	g := r.Group("/api/v1/admin/migration", middleware.AdminJWTAuth())
	g.GET("/sources", migrationhandler.Sources)
	g.GET("/files", migrationhandler.Files)
	g.GET("/jobs", migrationhandler.ListJobs)
	g.POST("/jobs", migrationhandler.CreateJob)
	g.GET("/jobs/:id", migrationhandler.GetJob)
	g.PUT("/jobs/:id", migrationhandler.UpdateJob)
	g.POST("/jobs/:id/probe", migrationhandler.Probe)
	g.POST("/jobs/:id/dry-run", migrationhandler.DryRun)
	g.POST("/jobs/:id/run", migrationhandler.Run)
	g.POST("/jobs/:id/cancel", migrationhandler.Cancel)
	g.POST("/jobs/:id/rollback", migrationhandler.Rollback)
	// 分片上传备份（每片 ≤ 3 MiB，绕过 4 MiB 请求体上限）
	g.POST("/uploads", migrationhandler.InitUpload)
	g.PUT("/uploads/:id", migrationhandler.PutChunk)
	g.POST("/uploads/:id/finish", migrationhandler.FinishUpload)
	g.DELETE("/uploads/:id", migrationhandler.AbortUpload)
	// 客户详情「历史记录」页签
	r.GET("/api/v1/admin/tenants/:id/legacy-records", middleware.AdminJWTAuth(), migrationhandler.LegacyRecords)

	// 供货侧：魔方 v10 上游协议兼容层（别人的魔方把本平台配置成供应商），挂在 /zjmf 下
	zjmfcompat.Register(r)
	zjmfcompat.StartPusher() // 实例状态变化 RSA 加密回推给下游魔方
}

// registerProAdminRoutes 商业版在 core.admin 模块里多出来的路由：实名认证的 KYC 审核（hz 生成）。
func registerProAdminRoutes(r *server.Hertz) {
	adminrealrouter.Register(r)
}

// registerUserReal 用户实名（extension.user-real 模块，hz 生成）。社区版里是空函数：模块名还在，什么也不注册。
func registerUserReal(r *server.Hertz) {
	userrealrouter.Register(r)
}
