package app

import (
	extpluginhandler "Printf/backend_template/biz/handler/extplugin"
	wasmpluginhandler "Printf/backend_template/biz/handler/wasmplugin"
	"Printf/backend_template/biz/model/entity"
	"bytes"
	"context"

	"Printf/backend_template/biz/handler/admin"
	"Printf/backend_template/biz/handler/adminentry"
	"Printf/backend_template/biz/handler/admininst"
	"Printf/backend_template/biz/handler/aiassist"
	announcementhandler "Printf/backend_template/biz/handler/announcement"
	authhandler "Printf/backend_template/biz/handler/auth"
	"Printf/backend_template/biz/handler/autorenew"
	"Printf/backend_template/biz/handler/backup"
	carthandler "Printf/backend_template/biz/handler/cart"
	cataloghandler "Printf/backend_template/biz/handler/catalog"
	"Printf/backend_template/biz/handler/common"
	"Printf/backend_template/biz/handler/compliance"
	crmhandler "Printf/backend_template/biz/handler/crm"
	"Printf/backend_template/biz/handler/currencycfg"
	"Printf/backend_template/biz/handler/licensing"
	"Printf/backend_template/biz/handler/logcenter"
	"Printf/backend_template/biz/handler/notifybell"
	"Printf/backend_template/biz/handler/notifytpl"
	"Printf/backend_template/biz/handler/opsjob"
	pluginhandler "Printf/backend_template/biz/handler/plugin"
	"Printf/backend_template/biz/handler/pluginmarket"
	producthandler "Printf/backend_template/biz/handler/product"
	"Printf/backend_template/biz/handler/product_images"
	"Printf/backend_template/biz/handler/promotion"
	"Printf/backend_template/biz/handler/provendpoint"
	"Printf/backend_template/biz/handler/setup"
	"Printf/backend_template/biz/handler/sitecms"
	spechandler "Printf/backend_template/biz/handler/spec"
	"Printf/backend_template/biz/handler/statuspage"
	"Printf/backend_template/biz/handler/taxrate"
	tenanthandler "Printf/backend_template/biz/handler/tenant"
	"Printf/backend_template/biz/handler/tenantmember"
	"Printf/backend_template/biz/handler/tenantmsg"
	"Printf/backend_template/biz/handler/updater"
	userhandler "Printf/backend_template/biz/handler/user"
	"Printf/backend_template/biz/handler/vmconsole"
	"Printf/backend_template/biz/handler/vmops"
	withdrawalhandler "Printf/backend_template/biz/handler/withdrawal"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/approval_service"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/ws"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// commonWSHub 公共 WebSocket 连接池，供 Application.Shutdown 关停其事件循环。
var commonWSHub *ws.Hub

// adminWSHub 管理端 WebSocket 连接池（live 事件广播用）
var adminWSHub *ws.Hub

// softTenantGroup 给 WebSocket 连接解析租户 ID 放进上下文，供 ws.ServeWS 做分组。
//
// 不用 middleware.TenantResolver：它对没有租户的用户会直接拒绝，而 WebSocket
// 只是"多一个分组"的事，解析不到就当没有分组，不能因此连不上。
func softTenantGroup() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if _, ok := c.Get("tenant_id"); ok {
			c.Next(ctx)
			return
		}
		if userID, ok := middleware.GetUserIDFromClaims(ctx, c); ok && userID > 0 && globals.DB != nil {
			var tenantID int64
			if err := globals.DB.Pool.QueryRow(ctx,
				`SELECT id FROM tenants WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&tenantID); err != nil || tenantID <= 0 {
				_ = globals.DB.Pool.QueryRow(ctx,
					`SELECT tenant_id FROM tenant_members WHERE user_id = $1 LIMIT 1`, userID).Scan(&tenantID)
			}
			if tenantID > 0 {
				c.Set("tenant_id", tenantID)
			}
		}
		c.Next(ctx)
	}
}

// RegisterCommonRoutes 注册模板内建的公共 HTTP 能力。
func RegisterCommonRoutes(r *server.Hertz) {
	// 人机验证：旧路径 /api/v1/captcha 保留；新页面统一走 /api/v1/auth/*。
	// 出题由当前生效的验证码插件决定（后台「登录注册设置」选择）。
	r.GET("/api/v1/captcha", authhandler.Captcha)
	r.POST("/api/v1/captcha/verify", common.VerifyCaptcha)
	r.GET("/api/v1/auth/options", authhandler.Options)
	r.GET("/api/v1/auth/captcha", authhandler.Captcha)
	// 三条都挂登录限流：验证码登录 / 找回密码是 6 位数字码的在线猜测面，
	// 发码是短信/邮件轰炸面。它们不经 hz 生成的 auth 路由组，那边的
	// LoginRateLimit 罩不到这里，得单独挂。
	r.POST("/api/v1/auth/send-code", middleware.LoginRateLimit(), authhandler.SendCode)
	r.POST("/api/v1/auth/login/code", middleware.LoginRateLimit(), authhandler.CodeLogin)
	r.POST("/api/v1/auth/reset-password", middleware.LoginRateLimit(), authhandler.ResetPassword)
	// 「登录注册设置」关闭账号密码登录前的提醒：多少账号没绑手机号 / 邮箱（关了就登不进来）
	r.GET("/api/v1/admin/auth/contactless-users", middleware.AdminJWTAuth(), authhandler.ContactlessUsers)

	// TenantResolver 不能省：子账号角色限权全靠它。少挂这一道，
	// readonly 子账号就能往平台上传文件（上传物与控制台/官网同源，
	// 是持久化 XSS 与存储滥用的入口），而"只读"这个名字承诺的正是不能写。
	r.POST("/api/v1/upload", middleware.JWTAuth(), middleware.TenantResolver(), common.UploadFile)

	// Hub 存成包级变量：它起了一个后台 goroutine，Application.Shutdown 要能停它，
	// 而 RegisterCommonRoutes 的签名（由 HTTPModule 契约固定）没法把它传出去。
	commonWSHub = ws.NewHub()
	go commonWSHub.Run()
	// 管理端单独一个连接池：身份是管理员 JWT，与用户端不能混在一个 map 里
	// （两边的 ID 空间各自独立，同一个数字不是同一个人）。
	adminWSHub = ws.NewHub()
	go adminWSHub.Run()
	// live 事件：管理端广播、租户端按租户分组投递（见 pkg/live）
	live.Send = func(ev live.Event) {
		msg := &ws.Message{Event: live.EventName, Data: ev}
		adminWSHub.Broadcast(msg)
		if ev.TenantID != 0 {
			commonWSHub.SendToGroup(ev.TenantID, msg)
		}
	}
	// 用户端 WebSocket 带上租户分组（不强制：没有租户的用户也能连，只是收不到租户事件）
	r.GET("/api/v1/ws", middleware.JWTAuth(), softTenantGroup(), ws.ServeWS(commonWSHub, nil))
	r.GET("/api/v1/admin/ws", middleware.AdminJWTAuth(), ws.ServeAdminWS(adminWSHub, nil))

	r.GET("/api/v1/dict/:type", common.GetDict)
	r.GET("/api/v1/dict/list", common.ListDicts)
	r.POST("/api/v1/admin/dict", middleware.AdminJWTAuth(), common.SetDict)

	r.GET("/api/v1/admin/monitor", middleware.AdminJWTAuth(), admin.GetSystemInfo)

	adminOnline := r.Group("/api/v1/admin/online", middleware.AdminJWTAuth())
	adminOnline.GET("/users", admin.GetOnlineUsers)
	adminOnline.POST("/force-logout", admin.ForceLogout)

	// 插件管理（列表 / 启停 / 配置）
	adminPlugins := r.Group("/api/v1/admin/plugins", middleware.AdminJWTAuth())
	adminPlugins.GET("", pluginhandler.ListPlugins)
	adminPlugins.POST("/:name/enable", pluginhandler.EnablePlugin)
	adminPlugins.POST("/:name/disable", pluginhandler.DisablePlugin)
	adminPlugins.PUT("/:name/config", pluginhandler.SaveConfig)
	adminPlugins.GET("/:name/options", pluginhandler.GetOptions)
	adminPlugins.GET("/:name/product-specs", pluginhandler.GetProductSpecs)
	adminPlugins.POST("/:name/sync-images", pluginhandler.SyncImages)

	// 外部插件（进程外，第三方自己部署的 HTTP 服务）：登记 / 预览 / 启停 / 刷新 / 探活 / 删除。
	// 登记后它就出现在上面的插件管理列表里，启用与参数照旧在那里配。
	adminExt := r.Group("/api/v1/admin/external-plugins", middleware.AdminJWTAuth())
	adminExt.GET("", extpluginhandler.List)
	adminExt.POST("", extpluginhandler.Add)
	adminExt.POST("/probe", extpluginhandler.Probe)
	adminExt.POST("/check-updates", extpluginhandler.CheckUpdates)
	adminExt.DELETE("/:id", extpluginhandler.Remove)
	adminExt.POST("/:id/enable", extpluginhandler.Enable)
	adminExt.POST("/:id/disable", extpluginhandler.Disable)
	adminExt.POST("/:id/refresh", extpluginhandler.Refresh)
	adminExt.POST("/:id/health", extpluginhandler.Health)

	// WASM 插件（沙箱内运行的 .wasm 文件）：上传/市场安装/启停/检查更新/升级/删除
	adminWasm := r.Group("/api/v1/admin/wasm-plugins", middleware.AdminJWTAuth())
	adminWasm.GET("", wasmpluginhandler.List)
	adminWasm.POST("", wasmpluginhandler.Upload)
	adminWasm.POST("/inspect", wasmpluginhandler.Inspect)
	adminWasm.POST("/install", wasmpluginhandler.InstallFromMarket)
	adminWasm.POST("/check-updates", wasmpluginhandler.CheckUpdates)
	adminWasm.DELETE("/:id", wasmpluginhandler.Remove)
	adminWasm.POST("/:id/enable", wasmpluginhandler.Enable)
	adminWasm.POST("/:id/disable", wasmpluginhandler.Disable)
	adminWasm.POST("/:id/upgrade", wasmpluginhandler.Upgrade)

	// ============ 官网内容（CMS）============
	// 公开只读：官网匿名可访问，只返回已启用内容。
	// bootstrap 一次性返回首屏所需全部内容，省掉十来个并发请求。
	// 官网页面（服务端渲染）、内置静态资源与旧地址跳转。写成具体路由而不是进 NoRoute：
	// 页面地址是有限的几个，匹配不上的才交给 NoRoute 兜底。
	sitecms.RegisterStorefrontRoutes(r)
	r.GET("/api/v1/site/bootstrap", sitecms.PublicBootstrap)
	r.GET("/api/v1/site/shell", sitecms.PublicShell)
	// 活动页自助领券：必须登录（没登录回 401，官网脚本据此跳去登录页）
	r.POST("/api/v1/site/coupons/claim", middleware.JWTAuth(), middleware.TenantResolver(), sitecms.ClaimCoupon)
	// 「关于我们」留言：匿名可提交，按 IP 限频（沿用登录接口那套限流）
	r.POST("/api/v1/site/leads", middleware.LoginRateLimit(), sitecms.PublicCreateLead)
	r.GET("/api/v1/site/version", sitecms.PublicVersion)
	r.GET("/api/v1/site/articles", sitecms.PublicArticles)
	r.GET("/api/v1/site/articles/:id", sitecms.PublicArticleDetail)
	// 官网商品详情/试算：匿名可读，但只对后台白名单里的商品生效，其余 404
	r.GET("/api/v1/site/products", sitecms.PublicProductsByIDs)
	r.GET("/api/v1/site/products/:id", sitecms.PublicProductDetail)
	r.POST("/api/v1/site/products/:id/quote", sitecms.PublicProductQuote)
	r.GET("/api/v1/site/template", sitecms.PublicActiveTemplate)

	// 复制商品（hz 生成的 products 路由组不便手改，挂在这里）
	r.POST("/api/v1/admin/products/:id/clone", middleware.AdminJWTAuth(), producthandler.CloneProduct)
	// 商品管理 2.6.0.0（两版都有）：批量删除 / 批量上架下架、已删除商品列表 + 恢复、上游来源筛选项。
	// 静态段（deleted、batch-delete…）优先于 hz 生成的 /products/:id，不冲突。权限点见 seedmenu/zz_product_manage.go
	r.POST("/api/v1/admin/products/batch-delete", middleware.AdminJWTAuth(), producthandler.BatchDeleteProducts)
	r.POST("/api/v1/admin/products/batch-status", middleware.AdminJWTAuth(), producthandler.BatchSetProductStatus)
	r.GET("/api/v1/admin/products/deleted", middleware.AdminJWTAuth(), producthandler.ListDeletedProducts)
	r.POST("/api/v1/admin/products/:id/restore", middleware.AdminJWTAuth(), producthandler.RestoreProduct)
	r.GET("/api/v1/admin/products/upstream-sources", middleware.AdminJWTAuth(), producthandler.ListUpstreamSources)
	// 用户端按实例取商品详情（升降配弹窗）：只给实例的主人，商品下架 / 已删除也给；公开商品详情照旧只给上架商品
	r.GET("/api/v1/service-instances/:id/product",
		middleware.JWTAuthOptional(), middleware.TenantResolver(), producthandler.GetInstanceProduct)
	// 规格组合规则（「CPU 为 4核 时内存只能选 4GB、8GB」）：上游同步来的只读，手配的可增删改
	r.GET("/api/v1/admin/products/:id/spec-rules", middleware.AdminJWTAuth(), spechandler.ListSpecRules)
	r.POST("/api/v1/admin/products/:id/spec-rules", middleware.AdminJWTAuth(), spechandler.CreateSpecRule)
	r.PUT("/api/v1/admin/spec-rules/:id", middleware.AdminJWTAuth(), spechandler.UpdateSpecRule)
	r.DELETE("/api/v1/admin/spec-rules/:id", middleware.AdminJWTAuth(), spechandler.DeleteSpecRule)

	// provisioner 接入点（同一插件多集群/多上游）
	adminEndpoints := r.Group("/api/v1/admin/provisioner-endpoints", middleware.AdminJWTAuth())
	adminEndpoints.GET("", provendpoint.List)
	adminEndpoints.POST("", provendpoint.Create)
	adminEndpoints.PUT("/:id", provendpoint.Update)
	adminEndpoints.DELETE("/:id", provendpoint.Delete)

	// 合规域：备案申请（工单式流转）。电子合同是商业版功能，路由在 pro_routes.go
	compl := r.Group("/api/v1", middleware.JWTAuth(), middleware.TenantResolver())
	compl.GET("/icp-filings", compliance.MyFilings)
	compl.POST("/icp-filings", compliance.CreateFiling)
	compl.PUT("/icp-filings/:id", compliance.UpdateFiling)
	compl.POST("/icp-filings/:id/submit", compliance.SubmitFiling)
	adminCompl := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	adminCompl.GET("/icp-filings", compliance.AdminFilings)
	adminCompl.POST("/icp-filings/:id/review", compliance.AdminReviewFiling)

	// 实例自助运维：电源操作 + 远端状态（PowerOperator 可选能力，见 pkg/plugin/power.go）
	vmOps := r.Group("/api/v1/service-instances", middleware.JWTAuth(), middleware.TenantResolver(), vmops.ActionLog(entity.ActorUser))
	vmOps.POST("/:id/power", vmops.Power)
	vmOps.GET("/:id/remote-status", vmops.RemoteStatus)
	// 用户端此前没有主机运行态/凭据接口，控制台的「登录信息/系统信息/实例规格」就没有数据源
	// 列表页批量取主机简要信息（IP、系统、电源态）：只读本地主机表，不逐台同步上游
	vmOps.GET("/host-briefs", vmops.HostBriefs)
	vmOps.GET("/:id/host", vmops.Host)
	vmOps.GET("/:id/credentials", vmops.Credentials)
	vmOps.GET("/:id/snapshots", vmops.Snapshots)
	vmOps.POST("/:id/snapshots", vmops.CreateSnapshot)
	vmOps.DELETE("/:id/snapshots/:name", vmops.DeleteSnapshot)
	vmOps.POST("/:id/snapshots/:name/rollback", vmops.RollbackSnapshot)
	vmOps.GET("/:id/backups", vmops.Backups)
	vmOps.POST("/:id/backups", vmops.CreateBackup)
	vmOps.POST("/:id/backups/restore", vmops.RestoreBackup)
	vmOps.POST("/:id/backups/delete", vmops.DeleteBackup)
	vmOps.GET("/:id/firewall", vmops.FirewallRules)
	vmOps.POST("/:id/firewall", vmops.AddFirewallRule)
	vmOps.DELETE("/:id/firewall/:pos", vmops.DeleteFirewallRule)
	vmOps.GET("/:id/console", vmops.Console)
	// 第三批：能力探测 + 监控曲线 + 重装 + ISO + 附加 IP/rDNS（见 pkg/plugin/vmnet.go）
	vmOps.GET("/:id/capabilities", vmops.Capabilities)
	vmOps.GET("/:id/metrics-history", vmops.MetricsHistory)
	// 流量用量（#110 B5）：已用 / 额度 + 按天进出；能不能出看 /capabilities 的 traffic
	vmOps.GET("/:id/traffic", vmops.Traffic)
	vmOps.GET("/:id/os-images", vmops.OSImages)
	vmOps.POST("/:id/reinstall", vmops.Reinstall)
	vmOps.POST("/:id/reset-password", vmops.ResetPassword)
	vmOps.POST("/:id/rescue", vmops.Rescue)
	vmOps.GET("/:id/isos", vmops.ISOs)
	vmOps.POST("/:id/isos/attach", vmops.AttachISO)
	vmOps.POST("/:id/isos/detach", vmops.DetachISO)
	vmOps.GET("/:id/ips", vmops.IPs)
	vmOps.POST("/:id/ips", vmops.AttachIP)
	vmOps.POST("/:id/ips/detach", vmops.DetachIP)
	vmOps.POST("/:id/rdns", vmops.SetRDNS)
	// SSL 证书自助：查订单/验证信息/触发校验/取证书/下载（见 pkg/plugin/sslcert.go）
	vmOps.GET("/:id/ssl", vmops.SSLOrder)
	vmOps.GET("/:id/ssl/challenge", vmops.SSLChallenge)
	vmOps.POST("/:id/ssl/verify", vmops.SSLVerify)
	vmOps.GET("/:id/ssl/certificate", vmops.SSLCertificate)
	vmOps.GET("/:id/ssl/download", vmops.SSLDownload)
	// 用户端也能看插件声明的自定义动作（scope=user/both）
	vmOps.GET("/:id/actions", admininst.Actions)
	vmOps.POST("/:id/actions/:key", admininst.RunAction)
	vmOps.GET("/:id/logs", admininst.Logs)
	// 客户备注（2.6.1 #110 A2）：只改本地、不碰上游，暂停中也能改；操作记录由 ActionLog 落（customer-note.update）
	vmOps.PUT("/:id/customer-note", vmops.UpdateCustomerNote)
	// 费用页签（#110 A10）：订单 + 后付费账单，带支付方式、第三方交易号；原 /billing-history（只有账单）经典版还在用，不动
	vmOps.GET("/:id/fee-records", vmops.FeeRecords)

	// 管理端实例控制台：同一组 vmops handler 镜像到 admin 前缀（AdminOps 打标 → 不校验租户、
	// 已暂停/已过期也可操作），外加主机信息/凭据/开通控制/财务/改配/转移/任务日志等专属接口。
	// 权限点：tools/seed/seedmenu/menus.go 的 instanceConsole 段，与这里逐条对应。
	adminVM := r.Group("/api/v1/admin/service-instances", middleware.AdminJWTAuth(), vmops.AdminOps(), vmops.ActionLog(entity.ActorAdmin))
	// 改已暂停实例的「给客户看的说明」（#100）：权限沿用「暂停」（admin:service-instances::suspend:post，见 adminAuthorityAliases）
	adminVM.PUT("/:id/suspend-reason", admininst.UpdateSuspendReason)
	adminVM.POST("/:id/power", vmops.Power)
	adminVM.GET("/:id/remote-status", vmops.RemoteStatus)
	adminVM.GET("/:id/snapshots", vmops.Snapshots)
	adminVM.POST("/:id/snapshots", vmops.CreateSnapshot)
	adminVM.DELETE("/:id/snapshots/:name", vmops.DeleteSnapshot)
	adminVM.POST("/:id/snapshots/:name/rollback", vmops.RollbackSnapshot)
	adminVM.GET("/:id/backups", vmops.Backups)
	adminVM.POST("/:id/backups", vmops.CreateBackup)
	adminVM.POST("/:id/backups/restore", vmops.RestoreBackup)
	adminVM.POST("/:id/backups/delete", vmops.DeleteBackup)
	adminVM.GET("/:id/firewall", vmops.FirewallRules)
	adminVM.POST("/:id/firewall", vmops.AddFirewallRule)
	adminVM.DELETE("/:id/firewall/:pos", vmops.DeleteFirewallRule)
	adminVM.GET("/:id/console", vmops.Console)
	adminVM.GET("/:id/capabilities", vmops.Capabilities)
	adminVM.GET("/:id/metrics-history", vmops.MetricsHistory)
	adminVM.GET("/:id/os-images", vmops.OSImages)
	adminVM.POST("/:id/reinstall", vmops.Reinstall)
	adminVM.POST("/:id/reset-password", vmops.ResetPassword)
	adminVM.POST("/:id/rescue", vmops.Rescue)
	adminVM.GET("/:id/isos", vmops.ISOs)
	adminVM.POST("/:id/isos/attach", vmops.AttachISO)
	adminVM.POST("/:id/isos/detach", vmops.DetachISO)
	adminVM.GET("/:id/ips", vmops.IPs)
	adminVM.POST("/:id/ips", vmops.AttachIP)
	adminVM.POST("/:id/ips/detach", vmops.DetachIP)
	adminVM.POST("/:id/rdns", vmops.SetRDNS)
	adminVM.GET("/:id/ssl", vmops.SSLOrder)
	adminVM.GET("/:id/ssl/challenge", vmops.SSLChallenge)
	adminVM.POST("/:id/ssl/verify", vmops.SSLVerify)
	adminVM.GET("/:id/ssl/certificate", vmops.SSLCertificate)
	adminVM.GET("/:id/ssl/download", vmops.SSLDownload)
	// 管理端专属
	adminVM.GET("/:id/host", admininst.GetHost)
	adminVM.PUT("/:id/host", admininst.UpdateHost)
	adminVM.GET("/:id/credentials", admininst.Credentials)
	adminVM.POST("/:id/provision", admininst.Provision)
	adminVM.POST("/:id/activate", admininst.Activate)
	adminVM.POST("/:id/sync", admininst.Sync)
	adminVM.GET("/:id/tasks", admininst.Tasks)
	adminVM.GET("/:id/logs", admininst.Logs)
	adminVM.GET("/:id/actions", admininst.Actions)
	adminVM.POST("/:id/actions/:key", admininst.RunAction)
	adminVM.GET("/:id/panel-url", admininst.PanelURL)
	adminVM.PUT("/:id/billing", admininst.UpdateBilling)
	adminVM.POST("/:id/change-specs", admininst.ChangeSpecs)
	adminVM.POST("/:id/transfer", admininst.Transfer)
	adminVM.GET("/:id/related", admininst.Related)
	r.GET("/api/v1/admin/service-instance-hosts", middleware.AdminJWTAuth(), admininst.Hosts)
	// 控制台 WebSocket 代理：一次性 token 鉴权（签发在 /:id/console），noVNC 页面直连它
	r.GET("/api/v1/console/ws/:token", vmconsole.WS)

	// 租户站内消息 + 通知偏好（notify_service 客户事件落 tenant_messages）
	tenantMsg := r.Group("/api/v1", middleware.JWTAuth(), middleware.TenantResolver())
	tenantMsg.GET("/messages", tenantmsg.List)
	tenantMsg.GET("/messages/unread-count", tenantmsg.UnreadCount)
	tenantMsg.POST("/messages/:id/read", tenantmsg.MarkRead)
	tenantMsg.POST("/messages/read-all", tenantmsg.ReadAll)
	tenantMsg.DELETE("/messages/:id", tenantmsg.Delete)
	tenantMsg.POST("/messages/clear-read", tenantmsg.ClearRead)
	tenantMsg.GET("/notify-preferences", tenantmsg.GetPrefs)
	tenantMsg.PUT("/notify-preferences", tenantmsg.SavePrefs)
	// 语言偏好：决定邮件/短信/站内信用什么语言（页面语言由前端自己切）
	tenantMsg.GET("/locale", tenantmsg.GetLocale)
	tenantMsg.PUT("/locale", tenantmsg.SetLocale)
	// 余额预警阈值：客户自己设，low_balance_alert 任务优先用它，没设才用平台默认。
	// 挂在 /asset-accounts 下，财务子账号可改、只读子账号不可改（见 TenantResolver 的角色限权）
	tenantMsg.GET("/asset-accounts/balance-alert", tenantmsg.GetBalanceAlert)
	tenantMsg.PUT("/asset-accounts/balance-alert", tenantmsg.SetBalanceAlert)

	// 改联系邮箱 / 手机前收验证码（保存走 PUT /api/v1/tenant）；和设置密码的发码接口一样挂登录限流
	tenantMsg.POST("/tenant/contact/send-code", middleware.LoginRateLimit(), tenanthandler.SendContactCode)

	// 租户子账号（团队成员）：仅 owner/admin 可管理；角色限权在 TenantResolver 内
	tenantMsg.GET("/tenant/my-role", tenantmember.MyRole)
	tenantMsg.GET("/tenant/members", tenantmember.List)
	tenantMsg.POST("/tenant/members", tenantmember.Create)
	tenantMsg.PUT("/tenant/members/:id", tenantmember.UpdateRole)
	tenantMsg.DELETE("/tenant/members/:id", tenantmember.Delete)

	// 网站公告（announcements 表）：公开只读 + 管理端 CRUD。
	// 服务早已写好但一直没接路由（租户/官网无公告可看），此处补全闭环。
	r.GET("/api/v1/announcements", announcementhandler.PublicList)
	r.GET("/api/v1/announcements/:id", announcementhandler.PublicGet)
	adminAnnouncements := r.Group("/api/v1/admin/announcements", middleware.AdminJWTAuth())
	adminAnnouncements.GET("", announcementhandler.AdminList)
	adminAnnouncements.POST("", announcementhandler.AdminCreate)
	adminAnnouncements.PUT("/:id", announcementhandler.AdminUpdate)
	adminAnnouncements.DELETE("/:id", announcementhandler.AdminDelete)

	// 邮件模板 / 短信模板 / 发送设置（notify_templates / notify_event_settings）
	adminNotify := r.Group("/api/v1/admin/notify", middleware.AdminJWTAuth())
	adminNotify.GET("/catalog", notifytpl.Catalog)
	adminNotify.GET("/templates", notifytpl.ListTemplates)
	adminNotify.POST("/templates", notifytpl.CreateTemplate)
	adminNotify.PUT("/templates/:id", notifytpl.UpdateTemplate)
	adminNotify.PUT("/templates/:id/enabled", notifytpl.ToggleTemplate)
	adminNotify.DELETE("/templates/:id", notifytpl.DeleteTemplate)
	adminNotify.POST("/templates/:id/test", notifytpl.TestTemplate)
	adminNotify.GET("/settings", notifytpl.ListSettings)
	adminNotify.PUT("/settings", notifytpl.SaveSettings)

	// 日志中心：各类流水的全局分页视图 + 应用日志文件尾部
	adminLogs := r.Group("/api/v1/admin/logs", middleware.AdminJWTAuth())
	adminLogs.GET("/notifications", logcenter.Notifications)
	adminLogs.GET("/inbox", logcenter.Inbox)
	adminLogs.GET("/api-calls", logcenter.ApiCalls)
	adminLogs.GET("/jobs", logcenter.JobRuns)
	adminLogs.GET("/instance-actions", logcenter.InstanceActions)
	adminLogs.GET("/system", logcenter.SystemLog)

	// 管理端：站点配置 / 轮播 / 解决方案 / 新闻 / 内容块
	//
	// invalidateSiteBootstrap 挂在组上而不是逐个接口里调：这组下面十几个写接口
	// 都会让 /api/v1/site/bootstrap 的缓存变脏，逐个补一行迟早漏，而且以后新增
	// 接口的人也未必知道有这回事。
	adminSite := r.Group("/api/v1/admin/site", middleware.AdminJWTAuth(), invalidateSiteBootstrap())
	adminSite.GET("/configs", sitecms.AdminListConfigs)
	adminSite.PUT("/configs", sitecms.AdminSaveConfigs)
	adminSite.GET("/banners", sitecms.AdminListBanners)
	adminSite.POST("/banners", sitecms.AdminSaveBanner)
	adminSite.DELETE("/banners/:id", sitecms.AdminDeleteBanner)
	adminSite.GET("/solutions", sitecms.AdminListSolutions)
	adminSite.POST("/solutions", sitecms.AdminSaveSolution)
	adminSite.DELETE("/solutions/:id", sitecms.AdminDeleteSolution)
	adminSite.GET("/articles", sitecms.AdminListArticles)
	adminSite.POST("/articles", sitecms.AdminSaveArticle)
	// 取单篇（带正文、封面）：编辑弹窗打开前先取。权限沿用「官网新闻-查看」（见 middleware.adminAuthorityAliases）
	adminSite.GET("/articles/:id", sitecms.AdminGetArticle)
	adminSite.DELETE("/articles/:id", sitecms.AdminDeleteArticle)
	adminSite.GET("/blocks", sitecms.AdminListBlocks)
	adminSite.POST("/blocks", sitecms.AdminSaveBlock)
	adminSite.DELETE("/blocks/:id", sitecms.AdminDeleteBlock)

	// 官网配图上传。/api/v1/upload 校验的是用户 JWT，后台拿管理员 JWT 请求会 401，
	// 所以配图必须走管理端这条独立入口。
	adminSite.POST("/upload", sitecms.AdminUploadSiteImage)
	adminSite.GET("/leads", sitecms.AdminListLeads)
	adminSite.PUT("/leads/:id", sitecms.AdminUpdateLead)
	adminSite.DELETE("/leads/:id", sitecms.AdminDeleteLead)

	// 模板管理（首页/用户页/后台/购物车）。
	// ⚠️ 上传的模板包含可执行的 HTML/JS，启用后直接对公众提供 —— 属高危操作，
	// 必须挂管理员鉴权，包体校验见 pkg/templatepkg。
	adminSite.GET("/templates", sitecms.AdminListTemplates)
	adminSite.POST("/templates/upload", sitecms.AdminUploadTemplate)
	adminSite.POST("/templates/:id/activate", sitecms.AdminActivateTemplate)
	adminSite.PUT("/templates/:id/config", sitecms.AdminSaveTemplateConfig)
	adminSite.DELETE("/templates/:id", sitecms.AdminDeleteTemplate)

	// 开发/接口文档：后台内嵌展示，只读
	adminDocs := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	adminDocs.GET("/docs", sitecms.AdminListDocs)
	adminDocs.GET("/docs/:name", sitecms.AdminGetDoc)
	adminDocs.GET("/docs-swagger", sitecms.AdminSwagger)

	// 模板静态资源：只读暴露解压后的模板目录，与业务上传目录分离。
	// PathRewrite 不能省 —— Hertz 的 FS 默认把完整请求路径拼在 Root 后面，
	// 少了它 /templates/home/x/index.html 会去找 <root>/templates/home/x/index.html，一律 404。
	//
	// clearStaticContentType 不能省，否则商店前台整站是一坨纯文本：
	// secure 中间件在 c.Next() 之前写安全头时会遍历响应头，而 Hertz 的
	// ResponseHeader.ContentType() 在类型为空时**返回默认值 text/plain**，
	// 这一遍历把假类型实打实写了进去；随后静态处理器的
	//     if len(hdr.ContentType()) == 0 { ctx.SetContentType(按扩展名算的类型) }
	// 判空不再成立，正确类型被丢弃。配合同时下发的 nosniff，浏览器会硬拦
	// text/plain 的 .css 与 .js（这两类正是 nosniff 强制生效的场景）。
	// 挂成组中间件而不是 r.Use：r.Use 会波及其后注册的所有路由。
	//
	// templateNoCache：模板文件是运营反复上传、原地替换的，必须每次回源核对（见该函数注释）。
	// templatePathRewrite：入口地址带版本段 /templates/_v/<ver>/…（sitecms.TemplateURL），这里剥掉。
	tpl := r.Group("/templates", clearStaticContentType(), templateNoCache())
	tpl.StaticFS("/", &app.FS{
		Root:               templateAssetRoot(),
		PathRewrite:        templatePathRewrite,
		IndexNames:         []string{"index.html"},
		GenerateIndexPages: false, // 不生成目录索引，避免泄漏模板文件清单
		Compress:           true,
	})

	// 独立商店入口：跳转到 shop 域当前启用模板的入口页。
	// 商店本身是模板包（纯静态 + 调 /api/v1/* 用户端接口），与官网模板同一套机制。
	r.GET("/shop", sitecms.ShopEntry)
	r.GET("/shop/", sitecms.ShopEntry)

	// 提现单管理（列表 / 放款 / 驳回）。补齐提现闭环：此前只有用户申请（冻结余额），
	// 没有任何放款或驳回路径，钱卡死在 frozen_amount 里且 TR 已记平台出款。
	adminWithdrawals := r.Group("/api/v1/admin/withdrawals", middleware.AdminJWTAuth())
	adminWithdrawals.GET("", withdrawalhandler.AdminListWithdrawal)
	// 审批中心配成多步时：放款要等前面的步骤审完，驳回任何一步都行；两者成功后都写审批记录（approval_service.LegacyGuard）
	adminWithdrawals.POST("/:id/approve",
		approval_service.LegacyGuard(approval_service.TypeWithdrawal, entity.ApprovalActionApprove),
		withdrawalhandler.AdminApproveWithdrawal)
	adminWithdrawals.POST("/:id/reject",
		approval_service.LegacyGuard(approval_service.TypeWithdrawal, entity.ApprovalActionReject),
		withdrawalhandler.AdminRejectWithdrawal)

	// 用户端商品目录聚合（分类 + 可售商品 + 起价/热门），目录页一次取齐
	// 商品目录总览：匿名可读（公开目录页 /catalog 与官网「产品」都走它）。
	// 只吐上架商品的公开字段（名称/描述/分类/封面/起价），没有渠道参数与内部字段。
	r.GET("/api/v1/catalog/overview", middleware.JWTAuthOptional(), cataloghandler.Overview)

	// 购物车（用户端）+ 商品增值服务
	userCart := r.Group("/api/v1/cart", middleware.JWTAuthOptional(), middleware.TenantResolver())
	userCart.GET("", carthandler.List)
	userCart.POST("", carthandler.Add)
	userCart.PUT("/:id", carthandler.Update)
	userCart.DELETE("/:id", carthandler.Remove)
	userCart.DELETE("", carthandler.Clear)
	// 非商品行（域名等）：kind 由业务包登记，见 cart_service/ext_lines.go
	userCart.POST("/ext", carthandler.ExtAdd)
	userCart.PUT("/ext/:id", carthandler.ExtUpdate)
	userCart.DELETE("/ext/:id", carthandler.ExtRemove)
	// 结算直接落一张多条目订单，是 order 域之外的第二个下单入口，同样要挡冻结租户
	userCart.POST("/checkout", middleware.TenantActive(), carthandler.Checkout)
	// 增值服务与自定义参数是商品目录的一部分，未登录选购也要看得到（结算才要登录）
	r.GET("/api/v1/products/:id/addons", middleware.JWTAuthOptional(), carthandler.ListAddons)
	adminAddons := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	adminAddons.GET("/products/:id/addons", carthandler.AdminListAddons)
	adminAddons.POST("/product-addons", carthandler.AdminSaveAddon)
	adminAddons.DELETE("/product-addons/:id", carthandler.AdminDeleteAddon)

	// 客户端：可用支付方式（已启用的支付插件 + 余额）
	r.GET("/api/v1/payment-methods", pluginhandler.ListPaymentMethods)

	// 客户端：商品可选镜像（下单选系统用），登录可读
	// 商品图片：与商品详情一样匿名可看（商店页要展示），只是图片列表，无内部字段
	r.GET("/api/v1/products/:id/images", middleware.JWTAuthOptional(), product_images.ListProductImages)
	// 公开商品分类（商店左侧分类栏）：只有上架商品的启用分类 + 在售数量
	r.GET("/api/v1/product-categories", middleware.JWTAuthOptional(), producthandler.ListPublicProductCategories)
	// 公开起价（商店卡片的「¥99 起 / 月」）：公开商品列表本身不带价格
	r.GET("/api/v1/product-prices", middleware.JWTAuthOptional(), producthandler.PublicPrices)
	// 客户端：商品的客户级开通参数（provisioner CustomerParamSchema，如 SSL 域名），购买页按此渲染
	r.GET("/api/v1/products/:id/customer-params", middleware.JWTAuthOptional(), product_images.ListProductCustomerParams)

	// 税率设置（管理端；出账引擎按启用税率计税）
	adminTax := r.Group("/api/v1/admin/tax-rates", middleware.AdminJWTAuth())
	adminTax.GET("", taxrate.ListTaxRates)
	adminTax.POST("", taxrate.CreateTaxRate)
	adminTax.PUT("/:id", taxrate.UpdateTaxRate)
	adminTax.DELETE("/:id", taxrate.DeleteTaxRate)

	// 币种与汇率（管理端）。记账本位币恒为 CNY，外币只影响标价与收款；
	// 汇率一律「1 外币 = N CNY」，每次录入插新行，旧行留档供订单回溯。
	adminCurrency := r.Group("/api/v1/admin/currencies", middleware.AdminJWTAuth())
	adminCurrency.GET("", currencycfg.ListCurrencies)
	adminCurrency.POST("", currencycfg.SaveCurrency)
	adminCurrency.GET("/base/preview", currencycfg.BasePreview)
	adminCurrency.POST("/base", currencycfg.SetBaseCurrency)
	adminRate := r.Group("/api/v1/admin/exchange-rates", middleware.AdminJWTAuth())
	adminRate.GET("", currencycfg.ListRateHistory)
	adminRate.POST("", currencycfg.SaveRate)
	// 自动同步：手动触发 + 每日定时开关（数据源 open.er-api.com，见 currencycfg/ratesync.go）
	adminRate.POST("/sync", currencycfg.SyncNow)
	adminRate.GET("/auto-sync", currencycfg.AutoSyncGet)
	adminRate.PUT("/auto-sync", currencycfg.AutoSyncSet)

	// 用户端只读币种表：商店要按启用币种展示标价
	r.GET("/api/v1/currencies", currencycfg.ListCurrencies)

	// 首次部署配置引导。状态尽量从实际数据推导，不另存「已完成」标记——
	// 管理员完全可能不走向导、直接去商品页建了商品，这时向导必须自动打勾。
	// 自助改密。此前系统里没有任何"改自己密码"的入口：
	// 管理员换不掉日志里打印的初始密码，客户密码疑似泄露只能提工单。
	// 两条都免菜单权限（admin:password:put 在 adminAuthWhitelist 里），
	// 否则一个没配菜单的新角色连改密码都做不到。
	r.PUT("/api/v1/admin/password", middleware.AdminJWTAuth(), adminentry.ChangePassword)
	// 管理员自助改资料（昵称/邮箱/手机/备注/头像），免菜单权限，见 adminentry/profile.go
	r.PUT("/api/v1/admin/profile", middleware.AdminJWTAuth(), adminentry.UpdateProfile)
	// 个人中心「最近登录记录」：只看自己的，免菜单权限（看全站要「登录日志」权限，见 admin_login_record）
	r.GET("/api/v1/admin/profile/login-records", middleware.AdminJWTAuth(), adminentry.MyLoginRecords)
	r.PUT("/api/v1/user/password", middleware.JWTAuth(), userhandler.ChangePassword)
	// 无密码账号（验证码 / 第三方注册）设置登录密码：验证码发到已绑定的手机号 / 邮箱。
	// 发码挂登录限流：与公开发码接口同样是短信 / 邮件的消耗面。
	r.POST("/api/v1/user/password/init/send-code", middleware.JWTAuth(), middleware.LoginRateLimit(), userhandler.SendInitPasswordCode)
	r.POST("/api/v1/user/password/init", middleware.JWTAuth(), middleware.LoginRateLimit(), userhandler.InitPassword)
	// 绑定 / 换绑邮箱与手机号（验证码校验），供个人中心「账号绑定」与验证码登录前置
	r.POST("/api/v1/user/contact/send-code", middleware.JWTAuth(), userhandler.SendBindCode)
	r.POST("/api/v1/user/contact/bind", middleware.JWTAuth(), userhandler.BindContact)

	// 当前登录用户的轻量信息（用户名/昵称/头像/租户/实名状态/现金余额概要）。
	// 营销官网的静态页跨页面 fetch 它判断登录态并渲染右上角，所以响应字段
	// 是白名单，不含任何证件号/密码哈希/令牌（见 user_service.Me）。
	// 挂 TenantResolver 才拿得到 tenant_id —— 子账号成员靠它解析到所属团队。
	r.GET("/api/v1/user/me", middleware.JWTAuth(), middleware.TenantResolver(), userhandler.Me)
	// 个人中心「最近登录记录」：当前账号本人最近 20 次（子账号只看自己的，不看主账号的）
	r.GET("/api/v1/user/login-records", middleware.JWTAuth(), userhandler.MyLoginRecords)

	// 管理端登出：把当前令牌写进吊销黑名单。用户端登出走 /api/v1/auth/logout
	// （见 biz/router/auth），管理端此前压根没有对应接口——前端"退出登录"
	// 只是删掉本地令牌，那串字符在到期前照样能用。
	r.POST("/api/v1/admin/logout", middleware.AdminJWTAuth(), admin.AdminLogout)

	adminSetup := r.Group("/api/v1/admin/setup", middleware.AdminJWTAuth())
	adminSetup.GET("/status", setup.Status)
	adminSetup.POST("/password-done", setup.DismissPasswordStep)

	// 租户详情聚合 / CRM（客户摘要、资料扩展字段、跟进记录、客户维度日志、通知日志、
	// 交易汇总、推广关系、模拟登录）。hz 生成的 /admin/tenants 只有基础 CRUD，
	// 这些都是按 tenant_id 把散落各处的数据收拢到一个客户视角，见 biz/handler/crm。
	adminCrm := r.Group("/api/v1/admin/tenants", middleware.AdminJWTAuth())
	adminCrm.GET("/:id/summary", crmhandler.Summary)
	adminCrm.GET("/:id/profile", crmhandler.Profile)
	adminCrm.PUT("/:id/profile", crmhandler.UpdateProfile)
	adminCrm.GET("/:id/notes", crmhandler.ListNotes)
	adminCrm.POST("/:id/notes", crmhandler.CreateNote)
	adminCrm.PUT("/:id/notes/:note_id", crmhandler.PinNote)
	adminCrm.DELETE("/:id/notes/:note_id", crmhandler.DeleteNote)
	adminCrm.GET("/:id/activity-logs", crmhandler.ActivityLogs)
	adminCrm.GET("/:id/notification-logs", crmhandler.NotificationLogs)
	adminCrm.GET("/:id/transaction-summary", crmhandler.TransactionSummary)
	// 「以该客户登录」：独立权限点 admin:tenants::impersonate:post，先写审计再签发
	adminCrm.POST("/:id/impersonate", crmhandler.Impersonate)
	// 后台手工设置实名状态（两版都有，2.6.0.0）：必须填原因、记变更记录和操作日志；
	// 设置走独立权限点 admin:tenants::real-name-status:post，变更记录沿用「租户-详情」的权限
	adminCrm.POST("/:id/real-name-status", crmhandler.SetRealNameStatus)
	adminCrm.GET("/:id/real-name-status/logs", crmhandler.RealNameStatusLogs)
	// 租户列表补销售/分组两列（列表接口 proto 没这些字段，批量按 id 取）
	r.GET("/api/v1/admin/tenant-profiles", middleware.AdminJWTAuth(), crmhandler.ProfileIndex)
	// 客户分组（手动分组；与按消费自动升的会员等级是两回事）
	adminGroups := r.Group("/api/v1/admin/customer-groups", middleware.AdminJWTAuth())
	adminGroups.GET("", crmhandler.ListGroups)
	adminGroups.POST("", crmhandler.CreateGroup)
	adminGroups.PUT("/:id", crmhandler.UpdateGroup)
	adminGroups.DELETE("/:id", crmhandler.DeleteGroup)

	// 营销活动（管理端 CRUD + 公开生效活动）
	r.GET("/api/v1/promotions/active", promotion.PublicActive)
	adminPromo := r.Group("/api/v1/admin/promotions", middleware.AdminJWTAuth())
	adminPromo.GET("", promotion.AdminList)
	adminPromo.POST("", promotion.AdminSave)
	adminPromo.DELETE("/:id", promotion.AdminDelete)

	// 服务状态页（公开无需登录 + 管理端维护）
	r.GET("/api/v1/status", statuspage.Public)
	adminStatus := r.Group("/api/v1/admin/status", middleware.AdminJWTAuth())
	adminStatus.GET("/components", statuspage.AdminComponents)
	adminStatus.POST("/components", statuspage.AdminSaveComponent)
	adminStatus.DELETE("/components/:id", statuspage.AdminDeleteComponent)
	adminStatus.GET("/incidents", statuspage.AdminIncidents)
	adminStatus.POST("/incidents", statuspage.AdminCreateIncident)
	adminStatus.POST("/incidents/:id/update", statuspage.AdminUpdateIncident)

	// AI 客服助手（管理端）
	adminAI := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	adminAI.POST("/tickets/:id/ai-suggest", aiassist.SuggestForTicket)
	adminAI.GET("/ai/knowledge", aiassist.SearchKnowledge)

	// 运维：手动补跑计费任务 + 通知渠道测试 + 手工出账
	adminOps := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	// 授权管理。2.6.3.0 起没有任何接口因为授权被拦（原来的 LicenseGuard 拿掉了），
	// 授权只管在线更新和收费插件。
	adminLicense := r.Group("/api/v1/admin/license", middleware.AdminJWTAuth())
	adminLicense.GET("", licensing.Status)
	// 同一个接口换个不以 license 结尾的地址：宝塔站点默认的「禁止访问敏感文件」规则
	// （…|LICENSE|…)$ 会把 /api/v1/admin/license 在 nginx 就拦成 404。控制台用这个；
	// 老地址留着给已经在跑的旧控制台。权限点沿用「系统授权-查看」（见 adminAuthorityAliases）。
	adminLicense.GET("/status", licensing.Status)
	adminLicense.POST("/activate", licensing.Activate)
	adminLicense.POST("/import", licensing.Import)
	adminLicense.POST("/refresh", licensing.Refresh)

	// 在线更新。和授权页一样必须放行只读模式——授权过期往往正是
	// "该升级了"的信号，拦住升级会让人卡在旧版本上。
	adminUpdate := r.Group("/api/v1/admin/update", middleware.AdminJWTAuth())
	adminUpdate.GET("/check", updater.Check)
	adminUpdate.GET("/badge", updater.Badge)
	// 切换更新通道（稳定版 / 开发版），存库即生效
	adminUpdate.PUT("/channel", updater.SetChannel)

	// 数据库备份：手动备份、升级前自动备份、下载与删除。与在线更新一样放行只读模式。
	adminBackup := r.Group("/api/v1/admin/backups", middleware.AdminJWTAuth())
	adminBackup.GET("", backup.ListHandler)
	adminBackup.POST("", backup.CreateHandler)
	adminBackup.GET("/:name", backup.DownloadHandler)
	adminBackup.DELETE("/:name", backup.DeleteHandler)
	adminUpdate.GET("/progress", updater.Progress)
	adminUpdate.POST("/start", updater.Start)
	adminUpdate.POST("/rollback", updater.Rollback)

	// 插件市场（只读浏览）。放行只读模式：授权异常时更需要看清
	// 「我买了什么、缺哪一步」，拦住等于把排查入口也关了。
	adminMarket := r.Group("/api/v1/admin/plugin-market", middleware.AdminJWTAuth())
	adminMarket.GET("", pluginmarket.List)
	adminMarket.GET("/:slug", pluginmarket.Detail)
	adminMarket.GET("/:slug/docs/:doc", pluginmarket.Doc)

	// 管理后台入口码。改了之后旧链接立刻失效，前端保存时会明确提示
	adminEntry := r.Group("/api/v1/admin/entry-code", middleware.AdminJWTAuth())
	adminEntry.GET("", adminentry.Get)
	adminEntry.PUT("", adminentry.Set)

	adminOps.GET("/billing-jobs", opsjob.ListJobs)
	adminOps.POST("/billing-jobs/:name/run", opsjob.RunJob)
	// 执行历史：出账没出、欠费没停机时先查这里，不用翻服务器日志
	adminOps.GET("/billing-jobs/runs", opsjob.ListJobRuns)
	adminOps.POST("/notifications/test", opsjob.TestNotify)
	// 手工出账：与 hz 生成的 GET /api/v1/admin/invoices（列表）同路径不同方法，不冲突
	adminOps.POST("/invoices", opsjob.CreateInvoice)

	// 用户自助开关自动续费（此前只有管理端 PUT /admin/service-instances/:id 能改，
	// 用户开不了 → 63 台实例只有 2 台开着）。归属校验在 service + repo 两层都有。
	r.PUT("/api/v1/service-instances/:id/auto-renew",
		middleware.JWTAuthOptional(), middleware.TenantResolver(), autorenew.Set)

	// 页头通知铃铛：未读数 / 未读列表 / 一键已读（口径见 handler 包注释）
	// 与 hz 生成的 /api/v1/admin/messages/:id 同层，静态段优先于 :id 匹配，不冲突
	adminBell := r.Group("/api/v1/admin/messages", middleware.AdminJWTAuth())
	adminBell.GET("/unread-count", notifybell.UnreadCount)
	adminBell.GET("/unread", notifybell.UnreadList)
	adminBell.POST("/read-all", notifybell.MarkAllRead)

	// 支付网关异步回调（网关服务端调用，验签鉴权，不挂 JWT）
	r.POST("/api/v1/payments/alipay/notify", payment_service.AlipayNotify)
	r.POST("/api/v1/payments/wechat/notify", payment_service.WechatPayNotify)
	// USDT 链上监听服务回调（共享密钥鉴权）
	r.POST("/api/v1/payments/usdt/notify", payment_service.UsdtNotify)
	// 易支付异步回调（插件内 MD5 验签 + pid 归属校验）。彩虹易支付是 GET；
	// 也有兼容站点用 POST 表单推——不收 POST 的话它会落到下面的 :method 通用路由，被当成未知外部插件回 404
	r.GET("/api/v1/payments/epay/notify", payment_service.EpayNotify)
	r.POST("/api/v1/payments/epay/notify", payment_service.EpayNotify)
	// 进程外 / WASM 支付插件的异步回调：契约里承诺的 /api/v1/payments/<插件名>/notify。
	// 静态路由优先，上面四条内置渠道不会落到这里；只认注册表里的外部插件。
	r.POST("/api/v1/payments/:method/notify", payment_service.ExternalPaymentNotify)
	r.GET("/api/v1/payments/:method/notify", payment_service.ExternalPaymentNotify)

	// 线下渠道：用户上传付款凭证 + 管理端确认收款
	r.POST("/api/v1/payments/:paymentNo/voucher",
		middleware.JWTAuthOptional(), middleware.TenantResolver(), payment_service.SubmitPaymentVoucher)
	// 人工确认收款不分渠道，都归审批中心的「线下入款」管：多步时要等前面的步骤审完（approval_service.LegacyGuard），
	// 出厂 1 步时照旧执行并留审批记录。以前只管对公转账 / USDT，别的渠道的待支付单能一个人确认（复查问题 1）。
	r.POST("/api/v1/admin/payments/:id/confirm",
		middleware.AdminJWTAuth(),
		approval_service.LegacyGuard(approval_service.TypeOfflinePayment, entity.ApprovalActionApprove),
		payment_service.AdminConfirmPayment)
	// 后台「退回多收的钱」：对记成「没算进订单」的收款（重复收款等）代客户发起整笔退款，进「退款审批」（2.6.3.1）。
	// 权限沿用「退款-通过」（middleware.adminAuthorityAliases），角色里不多一项。
	r.POST("/api/v1/admin/payments/:id/duplicate-refund", middleware.AdminJWTAuth(), payment_service.AdminRefundDuplicatePayment)

	// 商业版独有的路由（社区版构建里是空函数），见 pro_routes.go / editions.md
	registerProCommonRoutes(r)
}

// templateAssetRoot 模板静态资源根目录。
// 与业务上传目录（storage/uploads）刻意分开：模板包内含可执行的 HTML/JS，
// 混放会让"用户上传的普通附件"有机会被当作模板资源提供出去。
func templateAssetRoot() string {
	if globals.Cfg != nil && globals.Cfg.Storage.TemplateRoot != "" {
		return globals.Cfg.Storage.TemplateRoot
	}
	return "./storage/templates"
}

// clearStaticContentType 清掉 secure 中间件提前写进响应的默认 Content-Type，
// 让静态文件处理器能用它按扩展名算出的真实类型。见上方 /templates 注册处的说明。
// invalidateSiteBootstrap 在管理端写操作成功后清掉官网 bootstrap 的缓存，
// 让后台的改动立刻反映到官网，而不用等 TTL 自然过期。
//
// 只认非 GET：这组里读接口占一半，跟着清缓存等于把缓存废掉。
// 只认 2xx：校验失败或鉴权失败的请求什么都没改，没必要让下一个访客去重建缓存。
func invalidateSiteBootstrap() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Next(ctx)
		if string(c.Request.Method()) == consts.MethodGet {
			return
		}
		if status := c.Response.StatusCode(); status >= 200 && status < 300 {
			sitecms.InvalidateBootstrap()
		}
	}
}

// templateNoCache 模板静态文件一律 Cache-Control: no-cache（可以缓存，但每次用前回源核对 Last-Modified）。
//
// 以前什么缓存头都不给，浏览器按启发式缓存、CDN 按扩展名自己定（常见是几天到一个月），
// 同一个 key 改完重新上传，访客和运营自己看到的仍是第一次传的那份——有客户
// 传了几轮都「前台还是官方的样式」。文件都很小，多一次 304 核对不值一提。
func templateNoCache() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Response.Header.Set("Cache-Control", "no-cache")
		c.Next(ctx)
	}
}

var stripTemplatesPrefix = app.NewPathSlashesStripper(1)

// templatePathRewrite /templates/_v/<ver>/shop/x/a.css → /shop/x/a.css；不带版本段的老地址照旧。
// 版本段只是让地址随每次上传变化（见 sitecms.TemplateURL），文件还是同一个目录里的。
func templatePathRewrite(c *app.RequestContext) []byte {
	p := stripTemplatesPrefix(c)
	if rest, ok := bytes.CutPrefix(p, []byte("/_v/")); ok {
		if i := bytes.IndexByte(rest, '/'); i >= 0 {
			return rest[i:]
		}
	}
	return p
}

func clearStaticContentType() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Response.Header.SetNoDefaultContentType(true)
		c.Response.Header.SetContentType("")
		c.Next(ctx)
	}
}
