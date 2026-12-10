// Package seedmenu 后台接口权限点清单（menus 表里 menu_type=1 的那些行）。
//
// 为什么单独成包、而不是留在 tools/seed 里：tools/seed 是 package main，
// 测试没法 import。而这份清单必须能被测试读到 ——
// biz/middleware/authority_coverage_test.go 会把它和实际注册的
// /api/v1/admin/* 路由逐条比对，漏种权限点当场变红。
//
// 漏种的后果不是"少一个开关"，而是**该接口对所有非 super_admin 角色永久 403**：
// authorizeAdmin 用 middleware.PathToAuthority(路由模板, 方法) 现算 authority，
// 命中角色菜单快照才放行；清单里没有的 authority 根本无从勾选，
// 于是角色配得再全也授不出去。这类故障只在"用非超管账号点某个按钮"时才暴露。
//
// 新增一条 /api/v1/admin/* 路由 = 必须在这里加一条 authority 与之逐字一致的记录。
package seedmenu

// Menu 一条接口级权限点。
type Menu struct {
	Title string
	Path  string
	// Authority 权限标识，取值必须与 middleware.PathToAuthority(路由模板, HTTP 方法)
	// 的输出逐字一致（:param 段变成空段），对不上就是"配了权限但永远不命中"。
	Authority string
}

// AdminMenus 返回全部后台接口权限点。
//
// 顺序即写库时的 sort_number，因此新增只往后追加、不要插在中间 ——
// seed 幂等靠 authority 做自然键，已存在的行不会被改写，
// 但插在中间会让新库与旧库的排序对不上。
func AdminMenus() []Menu {
	out := make([]Menu, 0, len(realNameAudit)+len(pageViews)+len(writeOps)+len(moduleOps)+len(instanceConsole)+len(crm))
	out = append(out, realNameAudit...)
	out = append(out, pageViews...)
	out = append(out, writeOps...)
	out = append(out, moduleOps...)
	out = append(out, instanceConsole...)
	out = append(out, crm...)
	out = append(out, interop...)
	out = append(out, channel...)
	out = append(out, siteLeads...)
	out = append(out, consoleMenus...)
	out = append(out, optionalMenus...) // 可选模块（域名、访问密钥、实例过户…）各自的文件在 init 里追加
	// 社区版构建去掉商业版独有接口的权限点（商业版原样返回），见 edition_community.go
	return editionMenus(out)
}

// optionalMenus 可选（商业版）模块的权限点，由各模块文件在 init 里追加（如 domain.go、commercial.go）。
var optionalMenus []Menu

// siteLeads 官网「关于我们」留言（2.5.0.0 上线时漏种，非超管角色一直 403）。
var siteLeads = []Menu{
	{Title: "官网留言-查看", Path: "/api/v1/admin/site/leads", Authority: "admin:site:leads:get"},
	{Title: "官网留言-处理", Path: "/api/v1/admin/site/leads/:id", Authority: "admin:site:leads::put"},
	{Title: "官网留言-删除", Path: "/api/v1/admin/site/leads/:id", Authority: "admin:site:leads::delete"},
}

// channel 渠道码与平台级只读 API Key（biz/handler/channel）。
// 「生成 / 吊销平台 Key」单独授权：能看渠道看板 ≠ 能给外部系统开数据口子。
var channel = []Menu{
	{Title: "渠道码-查看", Path: "/api/v1/admin/channel-codes", Authority: "admin:channel-codes:get"},
	{Title: "渠道码-新增", Path: "/api/v1/admin/channel-codes", Authority: "admin:channel-codes:post"},
	{Title: "渠道码-修改", Path: "/api/v1/admin/channel-codes/:id", Authority: "admin:channel-codes::put"},
	{Title: "渠道码-删除", Path: "/api/v1/admin/channel-codes/:id", Authority: "admin:channel-codes::delete"},
	{Title: "渠道码-统计", Path: "/api/v1/admin/channel-codes/:id/stats", Authority: "admin:channel-codes::stats:get"},
	{Title: "渠道码-绑定客户", Path: "/api/v1/admin/channel-codes/:id/bindings", Authority: "admin:channel-codes::bindings:get"},
	{Title: "平台API密钥-查看", Path: "/api/v1/admin/platform-api-keys", Authority: "admin:platform-api-keys:get"},
	{Title: "平台API密钥-生成", Path: "/api/v1/admin/platform-api-keys", Authority: "admin:platform-api-keys:post"},
	{Title: "平台API密钥-修改", Path: "/api/v1/admin/platform-api-keys/:id", Authority: "admin:platform-api-keys::put"},
	{Title: "平台API密钥-吊销", Path: "/api/v1/admin/platform-api-keys/:id/revoke", Authority: "admin:platform-api-keys::revoke:post"},
	{Title: "平台API密钥-调用日志", Path: "/api/v1/admin/platform-api-keys/:id/logs", Authority: "admin:platform-api-keys::logs:get"},
}

// interop 数据迁移向导（biz/handler/migration，模块 extension.interop）。
// 「执行导入」与「撤回」是两个独立权限点：能看报告、能预演 ≠ 能往生产库写 / 删。
var interop = []Menu{
	{Title: "数据迁移-来源系统", Path: "/api/v1/admin/migration/sources", Authority: "admin:migration:sources:get"},
	{Title: "数据迁移-备份文件列表", Path: "/api/v1/admin/migration/files", Authority: "admin:migration:files:get"},
	{Title: "数据迁移-任务列表", Path: "/api/v1/admin/migration/jobs", Authority: "admin:migration:jobs:get"},
	{Title: "数据迁移-新建任务", Path: "/api/v1/admin/migration/jobs", Authority: "admin:migration:jobs:post"},
	{Title: "数据迁移-任务详情", Path: "/api/v1/admin/migration/jobs/:id", Authority: "admin:migration:jobs::get"},
	{Title: "数据迁移-修改口径", Path: "/api/v1/admin/migration/jobs/:id", Authority: "admin:migration:jobs::put"},
	{Title: "数据迁移-探测", Path: "/api/v1/admin/migration/jobs/:id/probe", Authority: "admin:migration:jobs::probe:post"},
	{Title: "数据迁移-预演", Path: "/api/v1/admin/migration/jobs/:id/dry-run", Authority: "admin:migration:jobs::dry-run:post"},
	{Title: "数据迁移-执行导入", Path: "/api/v1/admin/migration/jobs/:id/run", Authority: "admin:migration:jobs::run:post"},
	{Title: "数据迁移-取消", Path: "/api/v1/admin/migration/jobs/:id/cancel", Authority: "admin:migration:jobs::cancel:post"},
	{Title: "数据迁移-撤回", Path: "/api/v1/admin/migration/jobs/:id/rollback", Authority: "admin:migration:jobs::rollback:post"},
	{Title: "租户-迁移历史记录", Path: "/api/v1/admin/tenants/:id/legacy-records", Authority: "admin:tenants::legacy-records:get"},
	// 备份分片上传（四个接口一起授权才有意义，UI 按 uploads:post 显示按钮）
	{Title: "数据迁移-上传备份(开始)", Path: "/api/v1/admin/migration/uploads", Authority: "admin:migration:uploads:post"},
	{Title: "数据迁移-上传备份(分片)", Path: "/api/v1/admin/migration/uploads/:id", Authority: "admin:migration:uploads::put"},
	{Title: "数据迁移-上传备份(完成)", Path: "/api/v1/admin/migration/uploads/:id/finish", Authority: "admin:migration:uploads::finish:post"},
	{Title: "数据迁移-上传备份(取消)", Path: "/api/v1/admin/migration/uploads/:id", Authority: "admin:migration:uploads::delete"},
	// 登录注册设置：关闭账号密码登录前统计没绑手机号 / 邮箱的账号（追加在最后，保持既有排序）
	{Title: "登录注册设置-无联系方式账号统计", Path: "/api/v1/admin/auth/contactless-users", Authority: "admin:auth:contactless-users:get"},
	// 渠道插件升级后待重新同步的商品（商品列表顶上的提示 / 一键同步；追加在最后，保持既有排序）
	{Title: "商品-待同步上游查看", Path: "/api/v1/admin/products/upstream-resync", Authority: "admin:products:upstream-resync:get"},
	{Title: "商品-一键同步上游", Path: "/api/v1/admin/products/upstream-resync", Authority: "admin:products:upstream-resync:post"},
}

// crm 租户详情聚合 / CRM（biz/handler/crm）。
// 「以该客户登录」单独一个权限点：能看客户详情 ≠ 能替客户登录，授权时按需勾。
var crm = []Menu{
	{Title: "租户-客户摘要", Path: "/api/v1/admin/tenants/:id/summary", Authority: "admin:tenants::summary:get"},
	{Title: "租户-CRM资料查看", Path: "/api/v1/admin/tenants/:id/profile", Authority: "admin:tenants::profile:get"},
	{Title: "租户-CRM资料修改", Path: "/api/v1/admin/tenants/:id/profile", Authority: "admin:tenants::profile:put"},
	{Title: "租户-跟进记录查看", Path: "/api/v1/admin/tenants/:id/notes", Authority: "admin:tenants::notes:get"},
	{Title: "租户-跟进记录新增", Path: "/api/v1/admin/tenants/:id/notes", Authority: "admin:tenants::notes:post"},
	{Title: "租户-跟进记录置顶", Path: "/api/v1/admin/tenants/:id/notes/:note_id", Authority: "admin:tenants::notes::put"},
	{Title: "租户-跟进记录删除", Path: "/api/v1/admin/tenants/:id/notes/:note_id", Authority: "admin:tenants::notes::delete"},
	{Title: "租户-客户日志", Path: "/api/v1/admin/tenants/:id/activity-logs", Authority: "admin:tenants::activity-logs:get"},
	{Title: "租户-通知日志", Path: "/api/v1/admin/tenants/:id/notification-logs", Authority: "admin:tenants::notification-logs:get"},
	{Title: "租户-交易汇总", Path: "/api/v1/admin/tenants/:id/transaction-summary", Authority: "admin:tenants::transaction-summary:get"},
	{Title: "租户-推广关系", Path: "/api/v1/admin/tenants/:id/referral", Authority: "admin:tenants::referral:get"},
	{Title: "租户-以该客户登录", Path: "/api/v1/admin/tenants/:id/impersonate", Authority: "admin:tenants::impersonate:post"},
	{Title: "租户-CRM资料批量", Path: "/api/v1/admin/tenant-profiles", Authority: "admin:tenant-profiles:get"},
	{Title: "客户分组-查看", Path: "/api/v1/admin/customer-groups", Authority: "admin:customer-groups:get"},
	{Title: "客户分组-新增", Path: "/api/v1/admin/customer-groups", Authority: "admin:customer-groups:post"},
	{Title: "客户分组-修改", Path: "/api/v1/admin/customer-groups/:id", Authority: "admin:customer-groups::put"},
	{Title: "客户分组-删除", Path: "/api/v1/admin/customer-groups/:id", Authority: "admin:customer-groups::delete"},
	// 汇率自动同步（币种与汇率页）
	{Title: "汇率-立即同步", Path: "/api/v1/admin/exchange-rates/sync", Authority: "admin:exchange-rates:sync:post"},
	{Title: "汇率-自动同步开关查看", Path: "/api/v1/admin/exchange-rates/auto-sync", Authority: "admin:exchange-rates:auto-sync:get"},
	{Title: "汇率-自动同步开关设置", Path: "/api/v1/admin/exchange-rates/auto-sync", Authority: "admin:exchange-rates:auto-sync:put"},
}

var realNameAudit = []Menu{
	// 实名调证：查某租户的核验流水（只含掩码），普通实名运营就能用
	{Title: "查询租户核验流水", Path: "/api/v1/admin/real-name/tenants/:id/verifications",
		Authority: "admin:real-name:tenants::verifications:get"},
	// ⚠️ 独立权限点：查看客户完整身份证号。
	// 刻意**不**与实名审批（admin:real-name::approve:post 等）合并——
	// 审批只需要看到掩码就能判断，能审批 ≠ 该看到完整证件号。
	// 授予这一条等于授予调证权限，每次调用都会写审计日志（operation_records，
	// module='realname'），理由见 realname_service/full_cert.go 的文件头。
	{Title: "查看完整证件信息(调证)", Path: "/api/v1/admin/real-name/verifications/:id/full-cert",
		Authority: "admin:real-name:verifications::full-cert:get"},
	// 人工路径（tenants.real_name_info）的调证入口，语义与上一条相同：独立授予、每次写审计。
	{Title: "查看待审完整证件信息(调证)", Path: "/api/v1/admin/real-name/pending/:tenant_id/full",
		Authority: "admin:real-name:pending::full:get"},
}

// ==================== 页面级查看权限点 ====================
//
// 与前端 code_eleadmim/src/utils/menu-util.ts 中 ADMIN_MENUS 的 authority
// 标注一一对应：授予某条 = 该角色在后台能看到对应菜单页（前端按 authority
// 过滤菜单），同时后端放行该页的主列表 GET 接口。两边用的是同一个字符串
// （middleware.PathToAuthority 的输出），改路由必须同步改这里和前端标注。
//
// 这里只种"查看"（列表 GET）权限点。写操作（POST/PUT/DELETE）的权限点
// 按需再加——先让"能不能看到这个页面"可以按角色授权。
var pageViews = []Menu{
	{Title: "租户-查看", Path: "/api/v1/admin/tenants", Authority: "admin:tenants:get"},
	{Title: "用户-查看", Path: "/api/v1/admin/users", Authority: "admin:users:get"},
	{Title: "实名待审-查看", Path: "/api/v1/admin/real-name/pending", Authority: "admin:real-name:pending:get"},
	{Title: "会员等级-查看", Path: "/api/v1/admin/membership-levels", Authority: "admin:membership-levels:get"},
	{Title: "代理商-查看", Path: "/api/v1/admin/resellers", Authority: "admin:resellers:get"},
	{Title: "客户健康分-查看", Path: "/api/v1/admin/health/scores", Authority: "admin:health:scores:get"},
	{Title: "商品-查看", Path: "/api/v1/admin/products", Authority: "admin:products:get"},
	{Title: "商品分类-查看", Path: "/api/v1/admin/product-categories", Authority: "admin:product-categories:get"},
	{Title: "优惠券模板-查看", Path: "/api/v1/admin/coupon-templates", Authority: "admin:coupon-templates:get"},
	{Title: "营销活动-查看", Path: "/api/v1/admin/promotions", Authority: "admin:promotions:get"},
	{Title: "订单-查看", Path: "/api/v1/admin/orders", Authority: "admin:orders:get"},
	{Title: "账单-查看", Path: "/api/v1/admin/invoices", Authority: "admin:invoices:get"},
	{Title: "支付记录-查看", Path: "/api/v1/admin/payments", Authority: "admin:payments:get"},
	{Title: "退款-查看", Path: "/api/v1/admin/refunds", Authority: "admin:refunds:get"},
	{Title: "开票申请-查看", Path: "/api/v1/admin/fapiao-requests", Authority: "admin:fapiao-requests:get"},
	{Title: "税率-查看", Path: "/api/v1/admin/tax-rates", Authority: "admin:tax-rates:get"},
	{Title: "币种与汇率-查看", Path: "/api/v1/admin/currencies", Authority: "admin:currencies:get"},
	{Title: "汇率历史-查看", Path: "/api/v1/admin/exchange-rates", Authority: "admin:exchange-rates:get"},
	{Title: "开放API密钥-查看", Path: "/api/v1/admin/open-api/keys", Authority: "admin:open-api:keys:get"},
	{Title: "开放API日志-查看", Path: "/api/v1/admin/open-api/logs", Authority: "admin:open-api:logs:get"},
	{Title: "代理商对账单-查看", Path: "/api/v1/admin/reseller-statements", Authority: "admin:reseller-statements:get"},
	{Title: "经营报表-查看", Path: "/api/v1/admin/reports/summary", Authority: "admin:reports:summary:get"},
	{Title: "资金流水-查看", Path: "/api/v1/admin/transaction-records", Authority: "admin:transaction-records:get"},
	{Title: "资源洞察-查看", Path: "/api/v1/admin/insight/advices", Authority: "admin:insight:advices:get"},
	{Title: "返佣结算-查看", Path: "/api/v1/admin/referral/commissions", Authority: "admin:referral:commissions:get"},
	{Title: "服务实例-查看", Path: "/api/v1/admin/service-instances", Authority: "admin:service-instances:get"},
	{Title: "用量记录-查看", Path: "/api/v1/admin/usage-records", Authority: "admin:usage-records:get"},
	{Title: "资源池-查看", Path: "/api/v1/admin/resource-pools", Authority: "admin:resource-pools:get"},
	{Title: "工单-查看", Path: "/api/v1/admin/tickets", Authority: "admin:tickets:get"},
	{Title: "知识库-查看", Path: "/api/v1/admin/kb/articles", Authority: "admin:kb:articles:get"},
	{Title: "公告与消息-查看", Path: "/api/v1/admin/messages", Authority: "admin:messages:get"},
	{Title: "通知模板-查看", Path: "/api/v1/admin/notification-templates", Authority: "admin:notification-templates:get"},
	{Title: "通知渠道-查看", Path: "/api/v1/admin/notification-configs", Authority: "admin:notification-configs:get"},
	{Title: "推送记录-查看", Path: "/api/v1/admin/notification-push-records", Authority: "admin:notification-push-records:get"},
	{Title: "服务状态-查看", Path: "/api/v1/admin/status/components", Authority: "admin:status:components:get"},
	{Title: "插件-查看", Path: "/api/v1/admin/plugins", Authority: "admin:plugins:get"},
	{Title: "官网首页区块-查看", Path: "/api/v1/admin/site/blocks", Authority: "admin:site:blocks:get"},
	{Title: "官网站点配置-查看", Path: "/api/v1/admin/site/configs", Authority: "admin:site:configs:get"},
	{Title: "官网模板-查看", Path: "/api/v1/admin/site/templates", Authority: "admin:site:templates:get"},
	{Title: "开发文档-查看", Path: "/api/v1/admin/docs", Authority: "admin:docs:get"},
	{Title: "管理员-查看", Path: "/api/v1/admin/admins", Authority: "admin:admins:get"},
	{Title: "角色-查看", Path: "/api/v1/admin/role/list", Authority: "admin:role:list:get"},
	{Title: "菜单-查看", Path: "/api/v1/admin/menus", Authority: "admin:menus:get"},
	{Title: "组织机构-查看", Path: "/api/v1/admin/organizations", Authority: "admin:organizations:get"},
	{Title: "系统配置-查看", Path: "/api/v1/admin/config/list", Authority: "admin:config:list:get"},
	{Title: "导入导出模板-查看", Path: "/api/v1/admin/data/template/list", Authority: "admin:data:template:list:get"},
	{Title: "操作日志-查看", Path: "/api/v1/admin/operation-records", Authority: "admin:operation-records:get"},
	{Title: "登录记录-查看", Path: "/api/v1/admin/login-records", Authority: "admin:login-records:get"},
	// ---- P0 新增页面（提现审批 / 系统监控 / 计费任务 / 网站公告）----
	{Title: "提现审批-查看", Path: "/api/v1/admin/withdrawals", Authority: "admin:withdrawals:get"},
	{Title: "系统监控-查看", Path: "/api/v1/admin/monitor", Authority: "admin:monitor:get"},
	{Title: "在线用户-查看", Path: "/api/v1/admin/online/users", Authority: "admin:online:users:get"},
	{Title: "计费任务-查看", Path: "/api/v1/admin/billing-jobs", Authority: "admin:billing-jobs:get"},
	{Title: "网站公告-查看", Path: "/api/v1/admin/announcements", Authority: "admin:announcements:get"},
	{Title: "通知模板-查看", Path: "/api/v1/admin/notify/templates", Authority: "admin:notify:templates:get"},
	{Title: "通知事件目录-查看", Path: "/api/v1/admin/notify/catalog", Authority: "admin:notify:catalog:get"},
	{Title: "通知发送设置-查看", Path: "/api/v1/admin/notify/settings", Authority: "admin:notify:settings:get"},
	{Title: "日志中心-通知外发日志", Path: "/api/v1/admin/logs/notifications", Authority: "admin:logs:notifications:get"},
	{Title: "日志中心-站内信日志", Path: "/api/v1/admin/logs/inbox", Authority: "admin:logs:inbox:get"},
	{Title: "日志中心-API 调用日志", Path: "/api/v1/admin/logs/api-calls", Authority: "admin:logs:api-calls:get"},
	{Title: "日志中心-定时任务日志", Path: "/api/v1/admin/logs/jobs", Authority: "admin:logs:jobs:get"},
	{Title: "日志中心-实例操作日志", Path: "/api/v1/admin/logs/instance-actions", Authority: "admin:logs:instance-actions:get"},
	{Title: "日志中心-系统日志", Path: "/api/v1/admin/logs/system", Authority: "admin:logs:system:get"},
	// ---- P1 新增页面（风控） ----
	{Title: "风控黑名单-查看", Path: "/api/v1/admin/risk/blacklists", Authority: "admin:risk:blacklists:get"},
	{Title: "风控事件-查看", Path: "/api/v1/admin/risk/events", Authority: "admin:risk:events:get"},
	// ---- P2 新增页面（合同/备案） ----
	{Title: "电子合同-查看", Path: "/api/v1/admin/contracts", Authority: "admin:contracts:get"},
	{Title: "备案申请-查看", Path: "/api/v1/admin/icp-filings", Authority: "admin:icp-filings:get"},
	{Title: "接入点-查看", Path: "/api/v1/admin/provisioner-endpoints", Authority: "admin:provisioner-endpoints:get"},
	// ---- 系统管理里此前漏种的页面（授权/在线更新/插件市场/后台入口）----
	// 不种的话这几个菜单的 authority 永远不在角色可勾选集合里，非 super_admin 看不到。
	{Title: "系统授权-查看", Path: "/api/v1/admin/license", Authority: "admin:license:get"},
	{Title: "在线更新-查看", Path: "/api/v1/admin/update/check", Authority: "admin:update:check:get"},
	{Title: "插件市场-查看", Path: "/api/v1/admin/plugin-market", Authority: "admin:plugin-market:get"},
	{Title: "插件市场-详情", Path: "/api/v1/admin/plugin-market/:slug", Authority: "admin:plugin-market::get"},
	{Title: "插件市场-文档", Path: "/api/v1/admin/plugin-market/:slug/docs/:doc", Authority: "admin:plugin-market::docs::get"},
	{Title: "在线更新-进度", Path: "/api/v1/admin/update/progress", Authority: "admin:update:progress:get"},
	{Title: "数据库备份-列表", Path: "/api/v1/admin/backups", Authority: "admin:backups:get"},
	{Title: "数据库备份-下载", Path: "/api/v1/admin/backups/:name", Authority: "admin:backups::get"},
	{Title: "后台入口-查看", Path: "/api/v1/admin/entry-code", Authority: "admin:entry-code:get"},
	{Title: "外部插件-列表", Path: "/api/v1/admin/external-plugins", Authority: "admin:external-plugins:get"},
	{Title: "外部插件-登记", Path: "/api/v1/admin/external-plugins", Authority: "admin:external-plugins:post"},
	{Title: "外部插件-预览清单", Path: "/api/v1/admin/external-plugins/probe", Authority: "admin:external-plugins:probe:post"},
	{Title: "外部插件-删除", Path: "/api/v1/admin/external-plugins/:id", Authority: "admin:external-plugins::delete"},
	{Title: "外部插件-启用", Path: "/api/v1/admin/external-plugins/:id/enable", Authority: "admin:external-plugins::enable:post"},
	{Title: "外部插件-停用", Path: "/api/v1/admin/external-plugins/:id/disable", Authority: "admin:external-plugins::disable:post"},
	{Title: "外部插件-刷新清单", Path: "/api/v1/admin/external-plugins/:id/refresh", Authority: "admin:external-plugins::refresh:post"},
	{Title: "外部插件-探活", Path: "/api/v1/admin/external-plugins/:id/health", Authority: "admin:external-plugins::health:post"},
	{Title: "外部插件-检查更新", Path: "/api/v1/admin/external-plugins/check-updates", Authority: "admin:external-plugins:check-updates:post"},
	{Title: "WASM插件-列表", Path: "/api/v1/admin/wasm-plugins", Authority: "admin:wasm-plugins:get"},
	{Title: "WASM插件-上传安装", Path: "/api/v1/admin/wasm-plugins", Authority: "admin:wasm-plugins:post"},
	{Title: "WASM插件-预览清单", Path: "/api/v1/admin/wasm-plugins/inspect", Authority: "admin:wasm-plugins:inspect:post"},
	{Title: "WASM插件-市场安装", Path: "/api/v1/admin/wasm-plugins/install", Authority: "admin:wasm-plugins:install:post"},
	{Title: "WASM插件-检查更新", Path: "/api/v1/admin/wasm-plugins/check-updates", Authority: "admin:wasm-plugins:check-updates:post"},
	{Title: "WASM插件-删除", Path: "/api/v1/admin/wasm-plugins/:id", Authority: "admin:wasm-plugins::delete"},
	{Title: "WASM插件-启用", Path: "/api/v1/admin/wasm-plugins/:id/enable", Authority: "admin:wasm-plugins::enable:post"},
	{Title: "WASM插件-停用", Path: "/api/v1/admin/wasm-plugins/:id/disable", Authority: "admin:wasm-plugins::disable:post"},
	{Title: "WASM插件-升级", Path: "/api/v1/admin/wasm-plugins/:id/upgrade", Authority: "admin:wasm-plugins::upgrade:post"},
}

// ==================== P0 页面的写操作权限点 ====================
// authority 与 middleware.PathToAuthority(路由模板, 方法) 逐字一致（:param → 空段）。
// 只种新页面用到的动作；存量模块的写权限点待统一梳理后再补。
var writeOps = []Menu{
	{Title: "币种-维护", Path: "/api/v1/admin/currencies", Authority: "admin:currencies:post"},
	{Title: "本位币-更换预览", Path: "/api/v1/admin/currencies/base/preview", Authority: "admin:currencies:base:preview:get"},
	{Title: "本位币-更换", Path: "/api/v1/admin/currencies/base", Authority: "admin:currencies:base:post"},
	{Title: "汇率-录入", Path: "/api/v1/admin/exchange-rates", Authority: "admin:exchange-rates:post"},
	{Title: "开放API密钥-风控", Path: "/api/v1/admin/open-api/keys/:id", Authority: "admin:open-api:keys::put"},
	{Title: "代理商-结算配置", Path: "/api/v1/admin/resellers/:id/settle", Authority: "admin:resellers::settle:put"},
	{Title: "对账单-补跑", Path: "/api/v1/admin/reseller-statements/generate", Authority: "admin:reseller-statements:generate:post"},
	{Title: "对账单-标记结清", Path: "/api/v1/admin/reseller-statements/:id/settle", Authority: "admin:reseller-statements::settle:post"},
	{Title: "提现-放款", Path: "/api/v1/admin/withdrawals/:id/approve", Authority: "admin:withdrawals::approve:post"},
	{Title: "提现-驳回", Path: "/api/v1/admin/withdrawals/:id/reject", Authority: "admin:withdrawals::reject:post"},
	{Title: "在线用户-强制下线", Path: "/api/v1/admin/online/force-logout", Authority: "admin:online:force-logout:post"},
	{Title: "计费任务-补跑", Path: "/api/v1/admin/billing-jobs/:name/run", Authority: "admin:billing-jobs::run:post"},
	{Title: "通知渠道-发送测试", Path: "/api/v1/admin/notifications/test", Authority: "admin:notifications:test:post"},
	{Title: "网站公告-新建", Path: "/api/v1/admin/announcements", Authority: "admin:announcements:post"},
	{Title: "网站公告-更新", Path: "/api/v1/admin/announcements/:id", Authority: "admin:announcements::put"},
	{Title: "网站公告-删除", Path: "/api/v1/admin/announcements/:id", Authority: "admin:announcements::delete"},
	{Title: "通知模板-新建", Path: "/api/v1/admin/notify/templates", Authority: "admin:notify:templates:post"},
	{Title: "通知模板-更新", Path: "/api/v1/admin/notify/templates/:id", Authority: "admin:notify:templates::put"},
	{Title: "通知模板-启停", Path: "/api/v1/admin/notify/templates/:id/enabled", Authority: "admin:notify:templates::enabled:put"},
	{Title: "通知模板-删除", Path: "/api/v1/admin/notify/templates/:id", Authority: "admin:notify:templates::delete"},
	{Title: "通知模板-测试发送", Path: "/api/v1/admin/notify/templates/:id/test", Authority: "admin:notify:templates::test:post"},
	{Title: "通知发送设置-保存", Path: "/api/v1/admin/notify/settings", Authority: "admin:notify:settings:put"},
	{Title: "风控黑名单-新建", Path: "/api/v1/admin/risk/blacklists", Authority: "admin:risk:blacklists:post"},
	{Title: "风控黑名单-删除", Path: "/api/v1/admin/risk/blacklists/:id", Authority: "admin:risk:blacklists::delete"},
	{Title: "备案-审核", Path: "/api/v1/admin/icp-filings/:id/review", Authority: "admin:icp-filings::review:post"},
	{Title: "接入点-新建", Path: "/api/v1/admin/provisioner-endpoints", Authority: "admin:provisioner-endpoints:post"},
	{Title: "接入点-更新", Path: "/api/v1/admin/provisioner-endpoints/:id", Authority: "admin:provisioner-endpoints::put"},
	{Title: "接入点-删除", Path: "/api/v1/admin/provisioner-endpoints/:id", Authority: "admin:provisioner-endpoints::delete"},
	// ---- 存量核心页的写操作权限点（按钮级 v-permission 用） ----
	{Title: "退款-通过", Path: "/api/v1/admin/refunds/:id/approve", Authority: "admin:refunds::approve:post"},
	{Title: "退款-拒绝", Path: "/api/v1/admin/refunds/:id/reject", Authority: "admin:refunds::reject:post"},
	{Title: "租户-冻结", Path: "/api/v1/admin/tenants/:id/freeze", Authority: "admin:tenants::freeze:post"},
	{Title: "租户-解冻", Path: "/api/v1/admin/tenants/:id/unfreeze", Authority: "admin:tenants::unfreeze:post"},
	{Title: "订单-取消", Path: "/api/v1/admin/orders/:id/cancel", Authority: "admin:orders::cancel:post"},
	// 「订单-代客下单」只管提交那一下。代客下单弹窗还要搜客户（租户-查看）、搜商品（商品-查看）、读商品的规格和在售周期
	// （商品-详情），这几个接口各有各的权限点，不因为代客下单放宽（#100 定的）：只勾代客下单的角色，弹窗打开后搜不到客户和商品。
	// 角色管理页的权限树只显示标题和权限标识，所以把要连带勾的写进标题；列的名字要和那几项的标题逐字一致
	// （admin_role_service/authority_retitle_test.go 会核对）。老部署上的旧标题由 EnsureAuthorityPoints 换掉（retitledAuthorities）。
	{Title: "订单-代客下单（需同时勾选：租户-查看、商品-查看、商品-详情）", Path: "/api/v1/admin/orders", Authority: "admin:orders:post"},
	{Title: "订单-调整金额/周期", Path: "/api/v1/admin/orders/:id/adjust", Authority: "admin:orders::adjust:post"},
	{Title: "订单-余额扣款", Path: "/api/v1/admin/orders/:id/pay-balance", Authority: "admin:orders::pay-balance:post"},
	{Title: "实例-暂停", Path: "/api/v1/admin/service-instances/:id/suspend", Authority: "admin:service-instances::suspend:post"},
	{Title: "实例-恢复", Path: "/api/v1/admin/service-instances/:id/unsuspend", Authority: "admin:service-instances::unsuspend:post"},
	{Title: "实例-终止", Path: "/api/v1/admin/service-instances/:id/terminate", Authority: "admin:service-instances::terminate:post"},
	// 自助改密。middleware.adminAuthWhitelist 里已放行（任何已登录管理员都必须能改自己的密码，
	// 否则新建的空权限角色连初始密码都换不掉），这里种一条只是为了在权限树里可见，
	// 前端能据此渲染入口；勾不勾都不影响该接口可用。
	{Title: "管理员-修改自己密码", Path: "/api/v1/admin/password", Authority: "admin:password:put"},
	// ---- 系统管理写操作：此前只种了「查看」，于是这几个页面进得去、按钮全 403 ----
	// 授权页三个动作。只种查看的话，非 super_admin 管理员打开授权页能看到状态，
	// 一点「激活/导入/刷新」就 403 —— 而只读降级模式下这正是唯一的出路。
	{Title: "系统授权-激活", Path: "/api/v1/admin/license/activate", Authority: "admin:license:activate:post"},
	{Title: "系统授权-导入", Path: "/api/v1/admin/license/import", Authority: "admin:license:import:post"},
	{Title: "系统授权-刷新", Path: "/api/v1/admin/license/refresh", Authority: "admin:license:refresh:post"},
	// 在线更新：check 是查看（在 pageViews 里），start/rollback 是写操作。
	{Title: "在线更新-开始", Path: "/api/v1/admin/update/start", Authority: "admin:update:start:post"},
	{Title: "在线更新-回滚", Path: "/api/v1/admin/update/rollback", Authority: "admin:update:rollback:post"},
	{Title: "在线更新-切换通道", Path: "/api/v1/admin/update/channel", Authority: "admin:update:channel:put"},
	{Title: "数据库备份-创建", Path: "/api/v1/admin/backups", Authority: "admin:backups:post"},
	{Title: "数据库备份-删除", Path: "/api/v1/admin/backups/:name", Authority: "admin:backups::delete"},
	// 后台入口码：改了旧链接立刻失效，属于写操作。
	{Title: "后台入口-修改", Path: "/api/v1/admin/entry-code", Authority: "admin:entry-code:put"},
}

// moduleOps 各业务模块的接口权限点。
//
// 这一整块是补上一次审计发现的空洞：上面三块只覆盖了 103 个 authority，
// 而实际注册的 /api/v1/admin/* 路由有 321 条 —— 其余 213 条
// （5 条自助接口在 middleware.adminAuthWhitelist 里免校验）
// 从来没有对应的权限点，非 super_admin 管理员访问一律 403，
// 整块模块（资产账户、优惠券、导入导出、账单、官网 CMS、报表、
// 资源池、通知配置、工单回复/指派/关闭、实名审批……）在后台等于不存在。
//
// 排序按业务域分组，组内按路径 + 方法（GET/POST/PUT/PATCH/DELETE）。
var moduleOps = []Menu{
	// ---- 用户与管理员 ----
	{Title: "管理员-新建", Path: "/api/v1/admin/admins", Authority: "admin:admins:post"},
	{Title: "管理员-详情", Path: "/api/v1/admin/admins/:id", Authority: "admin:admins::get"},
	{Title: "管理员-更新", Path: "/api/v1/admin/admins/:id", Authority: "admin:admins::put"},
	{Title: "管理员-删除", Path: "/api/v1/admin/admins/:id", Authority: "admin:admins::delete"},
	{Title: "菜单表单-查看", Path: "/api/v1/admin/menu-forms", Authority: "admin:menu-forms:get"},
	{Title: "菜单表单-新建", Path: "/api/v1/admin/menu-forms", Authority: "admin:menu-forms:post"},
	{Title: "菜单表单-详情", Path: "/api/v1/admin/menu-forms/:id", Authority: "admin:menu-forms::get"},
	{Title: "菜单表单-更新", Path: "/api/v1/admin/menu-forms/:id", Authority: "admin:menu-forms::put"},
	{Title: "菜单表单-删除", Path: "/api/v1/admin/menu-forms/:id", Authority: "admin:menu-forms::delete"},
	{Title: "菜单表单-按菜单查询", Path: "/api/v1/admin/menu-forms/by-menu/:menu_id", Authority: "admin:menu-forms:by-menu::get"},
	{Title: "菜单-新建", Path: "/api/v1/admin/menus", Authority: "admin:menus:post"},
	{Title: "菜单-详情", Path: "/api/v1/admin/menus/:menuId", Authority: "admin:menus::get"},
	{Title: "菜单-更新", Path: "/api/v1/admin/menus/:menuId", Authority: "admin:menus::put"},
	{Title: "菜单-删除", Path: "/api/v1/admin/menus/:menuId", Authority: "admin:menus::delete"},
	{Title: "组织机构-新建", Path: "/api/v1/admin/organizations", Authority: "admin:organizations:post"},
	{Title: "组织机构-详情", Path: "/api/v1/admin/organizations/:organizationId", Authority: "admin:organizations::get"},
	{Title: "组织机构-更新", Path: "/api/v1/admin/organizations/:organizationId", Authority: "admin:organizations::put"},
	{Title: "组织机构-删除", Path: "/api/v1/admin/organizations/:organizationId", Authority: "admin:organizations::delete"},
	{Title: "角色-新建", Path: "/api/v1/admin/role", Authority: "admin:role:post"},
	{Title: "角色-详情", Path: "/api/v1/admin/role/:roleId", Authority: "admin:role::get"},
	{Title: "角色-更新", Path: "/api/v1/admin/role/:roleId", Authority: "admin:role::put"},
	{Title: "角色-删除", Path: "/api/v1/admin/role/:roleId", Authority: "admin:role::delete"},
	{Title: "角色-权限查看", Path: "/api/v1/admin/role/:roleId/menus", Authority: "admin:role::menus:get"},
	{Title: "角色-权限分配", Path: "/api/v1/admin/role/:roleId/menus", Authority: "admin:role::menus:put"},
	{Title: "用户-新建", Path: "/api/v1/admin/users", Authority: "admin:users:post"},
	{Title: "用户-详情", Path: "/api/v1/admin/users/:id", Authority: "admin:users::get"},
	{Title: "用户-更新", Path: "/api/v1/admin/users/:id", Authority: "admin:users::put"},
	{Title: "用户-删除", Path: "/api/v1/admin/users/:id", Authority: "admin:users::delete"},
	{Title: "用户-资料修改", Path: "/api/v1/admin/users/:user_id", Authority: "admin:users::patch"},
	{Title: "用户-重置密码", Path: "/api/v1/admin/users/:user_id/reset-password", Authority: "admin:users::reset-password:post"},
	// ---- 实名与合规 ----
	{Title: "实名待审-通过", Path: "/api/v1/admin/real-name/:id/approve", Authority: "admin:real-name::approve:post"},
	{Title: "实名待审-驳回", Path: "/api/v1/admin/real-name/:id/reject", Authority: "admin:real-name::reject:post"},
	{Title: "实名认证-查看", Path: "/api/v1/admin/reals", Authority: "admin:reals:get"},
	{Title: "实名认证-更新状态", Path: "/api/v1/admin/reals/:id", Authority: "admin:reals::put"},
	{Title: "实名认证-KYC详情", Path: "/api/v1/admin/reals/kyc/:user_id", Authority: "admin:reals:kyc::get"},
	// ---- 租户与资产 ----
	{Title: "资产账户-余额调账", Path: "/api/v1/admin/asset-accounts/:id/adjust", Authority: "admin:asset-accounts::adjust:post"},
	{Title: "资产账户-冻结", Path: "/api/v1/admin/asset-accounts/:id/freeze", Authority: "admin:asset-accounts::freeze:post"},
	{Title: "资产账户-流水查看", Path: "/api/v1/admin/asset-accounts/:id/transactions", Authority: "admin:asset-accounts::transactions:get"},
	{Title: "资产账户-解冻", Path: "/api/v1/admin/asset-accounts/:id/unfreeze", Authority: "admin:asset-accounts::unfreeze:post"},
	{Title: "会员等级-新建", Path: "/api/v1/admin/membership-levels", Authority: "admin:membership-levels:post"},
	{Title: "会员等级-更新", Path: "/api/v1/admin/membership-levels/:id", Authority: "admin:membership-levels::put"},
	{Title: "会员等级-删除", Path: "/api/v1/admin/membership-levels/:id", Authority: "admin:membership-levels::delete"},
	{Title: "等级商品折扣-查看", Path: "/api/v1/admin/level-discounts", Authority: "admin:level-discounts:get"},
	{Title: "等级商品折扣-维护", Path: "/api/v1/admin/level-discounts", Authority: "admin:level-discounts:put"},
	{Title: "租户-详情", Path: "/api/v1/admin/tenants/:id", Authority: "admin:tenants::get"},
	{Title: "租户-更新", Path: "/api/v1/admin/tenants/:id", Authority: "admin:tenants::put"},
	{Title: "租户-资产账户查看", Path: "/api/v1/admin/tenants/:tenantId/asset-accounts", Authority: "admin:tenants::asset-accounts:get"},
	// ---- 商品与计价 ----
	{Title: "计价项-删除", Path: "/api/v1/admin/pricing-items/:id", Authority: "admin:pricing-items::delete"},
	{Title: "计价项-阶梯查看", Path: "/api/v1/admin/pricing-items/:itemId/tiers", Authority: "admin:pricing-items::tiers:get"},
	{Title: "计价项-阶梯维护", Path: "/api/v1/admin/pricing-items/:itemId/tiers", Authority: "admin:pricing-items::tiers:post"},
	{Title: "计价方案-更新", Path: "/api/v1/admin/pricing-plans/:id", Authority: "admin:pricing-plans::put"},
	{Title: "计价方案-删除", Path: "/api/v1/admin/pricing-plans/:id", Authority: "admin:pricing-plans::delete"},
	{Title: "计价方案-计价项查看", Path: "/api/v1/admin/pricing-plans/:planId/items", Authority: "admin:pricing-plans::items:get"},
	{Title: "计价方案-计价项新建", Path: "/api/v1/admin/pricing-plans/:planId/items", Authority: "admin:pricing-plans::items:post"},
	{Title: "商品增值服务-维护", Path: "/api/v1/admin/product-addons", Authority: "admin:product-addons:post"},
	{Title: "商品增值服务-删除", Path: "/api/v1/admin/product-addons/:id", Authority: "admin:product-addons::delete"},
	{Title: "商品分类-新建", Path: "/api/v1/admin/product-categories", Authority: "admin:product-categories:post"},
	{Title: "商品分类-更新", Path: "/api/v1/admin/product-categories/:id", Authority: "admin:product-categories::put"},
	{Title: "商品分类-删除", Path: "/api/v1/admin/product-categories/:id", Authority: "admin:product-categories::delete"},
	{Title: "商品-新建", Path: "/api/v1/admin/products", Authority: "admin:products:post"},
	{Title: "商品-详情", Path: "/api/v1/admin/products/:id", Authority: "admin:products::get"},
	{Title: "商品-更新", Path: "/api/v1/admin/products/:id", Authority: "admin:products::put"},
	{Title: "商品-删除", Path: "/api/v1/admin/products/:id", Authority: "admin:products::delete"},
	{Title: "商品-同步上游规格", Path: "/api/v1/admin/products/:id/sync-upstream-specs", Authority: "admin:products::sync-upstream-specs:post"},
	{Title: "商品-上游预览", Path: "/api/v1/admin/products/upstream-preview", Authority: "admin:products:upstream-preview:get"},
	{Title: "商品-跟随上游导入", Path: "/api/v1/admin/products/import-upstream", Authority: "admin:products:import-upstream:post"},
	{Title: "商品-同步上游", Path: "/api/v1/admin/products/:id/resync-upstream", Authority: "admin:products::resync-upstream:post"},
	{Title: "商品-加价规则", Path: "/api/v1/admin/products/:id/markup", Authority: "admin:products::markup:put"},
	{Title: "商品-转自定价", Path: "/api/v1/admin/products/:id/follow-off", Authority: "admin:products::follow-off:post"},
	{Title: "商品-组合规则查看", Path: "/api/v1/admin/products/:id/spec-rules", Authority: "admin:products::spec-rules:get"},
	{Title: "商品-组合规则新建", Path: "/api/v1/admin/products/:id/spec-rules", Authority: "admin:products::spec-rules:post"},
	{Title: "组合规则-更新", Path: "/api/v1/admin/spec-rules/:id", Authority: "admin:spec-rules::put"},
	{Title: "组合规则-删除", Path: "/api/v1/admin/spec-rules/:id", Authority: "admin:spec-rules::delete"},
	{Title: "商品-增值服务查看", Path: "/api/v1/admin/products/:id/addons", Authority: "admin:products::addons:get"},
	{Title: "商品-计价方案查看", Path: "/api/v1/admin/products/:productId/pricing-plans", Authority: "admin:products::pricing-plans:get"},
	{Title: "商品-计价方案新建", Path: "/api/v1/admin/products/:productId/pricing-plans", Authority: "admin:products::pricing-plans:post"},
	{Title: "商品-规格模板查看", Path: "/api/v1/admin/products/:productId/spec-templates", Authority: "admin:products::spec-templates:get"},
	{Title: "商品-规格模板新建", Path: "/api/v1/admin/products/:productId/spec-templates", Authority: "admin:products::spec-templates:post"},
	{Title: "规格选项-删除", Path: "/api/v1/admin/spec-options/:id", Authority: "admin:spec-options::delete"},
	{Title: "规格模板-更新", Path: "/api/v1/admin/spec-templates/:id", Authority: "admin:spec-templates::put"},
	{Title: "规格模板-删除", Path: "/api/v1/admin/spec-templates/:id", Authority: "admin:spec-templates::delete"},
	{Title: "规格模板-选项查看", Path: "/api/v1/admin/spec-templates/:templateId/options", Authority: "admin:spec-templates::options:get"},
	{Title: "规格模板-选项新建", Path: "/api/v1/admin/spec-templates/:templateId/options", Authority: "admin:spec-templates::options:post"},
	// ---- 营销 ----
	{Title: "优惠券模板-新建", Path: "/api/v1/admin/coupon-templates", Authority: "admin:coupon-templates:post"},
	{Title: "优惠券模板-更新", Path: "/api/v1/admin/coupon-templates/:id", Authority: "admin:coupon-templates::put"},
	{Title: "优惠券模板-删除", Path: "/api/v1/admin/coupon-templates/:id", Authority: "admin:coupon-templates::delete"},
	{Title: "优惠券模板-批量生成", Path: "/api/v1/admin/coupon-templates/:id/generate", Authority: "admin:coupon-templates::generate:post"},
	{Title: "优惠券模板-定向发放", Path: "/api/v1/admin/coupon-templates/:id/issue", Authority: "admin:coupon-templates::issue:post"},
	{Title: "优惠券-查看", Path: "/api/v1/admin/coupons", Authority: "admin:coupons:get"},
	{Title: "营销活动-新建", Path: "/api/v1/admin/promotions", Authority: "admin:promotions:post"},
	{Title: "营销活动-删除", Path: "/api/v1/admin/promotions/:id", Authority: "admin:promotions::delete"},
	{Title: "返佣结算-撤销", Path: "/api/v1/admin/referral/commissions/:id/revoke", Authority: "admin:referral:commissions::revoke:post"},
	{Title: "返佣配置-查看", Path: "/api/v1/admin/referral/config", Authority: "admin:referral:config:get"},
	{Title: "返佣配置-更新", Path: "/api/v1/admin/referral/config", Authority: "admin:referral:config:put"},
	{Title: "返佣结算-立即结算", Path: "/api/v1/admin/referral/settle-now", Authority: "admin:referral:settle-now:post"},
	// ---- 交易与资金 ----
	{Title: "计费任务-执行记录", Path: "/api/v1/admin/billing-jobs/runs", Authority: "admin:billing-jobs:runs:get"},
	{Title: "开票申请-开具", Path: "/api/v1/admin/fapiao-requests/:id/issue", Authority: "admin:fapiao-requests::issue:post"},
	{Title: "开票申请-驳回", Path: "/api/v1/admin/fapiao-requests/:id/reject", Authority: "admin:fapiao-requests::reject:post"},
	{Title: "账单-新建", Path: "/api/v1/admin/invoices", Authority: "admin:invoices:post"},
	{Title: "账单-详情", Path: "/api/v1/admin/invoices/:id", Authority: "admin:invoices::get"},
	{Title: "账单-调整", Path: "/api/v1/admin/invoices/:id/adjust", Authority: "admin:invoices::adjust:post"},
	{Title: "账单-作废", Path: "/api/v1/admin/invoices/:id/void", Authority: "admin:invoices::void:post"},
	{Title: "订单-详情", Path: "/api/v1/admin/orders/:id", Authority: "admin:orders::get"},
	{Title: "订单-更新", Path: "/api/v1/admin/orders/:id", Authority: "admin:orders::put"},
	{Title: "支付记录-详情", Path: "/api/v1/admin/payments/:id", Authority: "admin:payments::get"},
	{Title: "支付记录-确认线下收款", Path: "/api/v1/admin/payments/:id/confirm", Authority: "admin:payments::confirm:post"},
	{Title: "支付记录-同步渠道状态", Path: "/api/v1/admin/payments/:id/sync", Authority: "admin:payments::sync:post"},
	{Title: "退款-详情", Path: "/api/v1/admin/refunds/:id", Authority: "admin:refunds::get"},
	{Title: "税率-新建", Path: "/api/v1/admin/tax-rates", Authority: "admin:tax-rates:post"},
	{Title: "税率-更新", Path: "/api/v1/admin/tax-rates/:id", Authority: "admin:tax-rates::put"},
	{Title: "税率-删除", Path: "/api/v1/admin/tax-rates/:id", Authority: "admin:tax-rates::delete"},
	// ---- 资源与实例 ----
	{Title: "云资源类型-查看", Path: "/api/v1/admin/cloud-resource-types", Authority: "admin:cloud-resource-types:get"},
	{Title: "云资源类型-新建", Path: "/api/v1/admin/cloud-resource-types", Authority: "admin:cloud-resource-types:post"},
	{Title: "云资源类型-更新", Path: "/api/v1/admin/cloud-resource-types/:id", Authority: "admin:cloud-resource-types::put"},
	{Title: "云资源类型-删除", Path: "/api/v1/admin/cloud-resource-types/:id", Authority: "admin:cloud-resource-types::delete"},
	{Title: "资源域-查看", Path: "/api/v1/admin/resource-domains", Authority: "admin:resource-domains:get"},
	{Title: "资源域-新建", Path: "/api/v1/admin/resource-domains", Authority: "admin:resource-domains:post"},
	{Title: "资源域-更新", Path: "/api/v1/admin/resource-domains/:id", Authority: "admin:resource-domains::put"},
	{Title: "资源域-删除", Path: "/api/v1/admin/resource-domains/:id", Authority: "admin:resource-domains::delete"},
	{Title: "资源实例-更新", Path: "/api/v1/admin/resource-instances/:id", Authority: "admin:resource-instances::put"},
	{Title: "资源实例-删除", Path: "/api/v1/admin/resource-instances/:id", Authority: "admin:resource-instances::delete"},
	{Title: "资源池-新建", Path: "/api/v1/admin/resource-pools", Authority: "admin:resource-pools:post"},
	{Title: "资源池-更新", Path: "/api/v1/admin/resource-pools/:id", Authority: "admin:resource-pools::put"},
	{Title: "资源池-删除", Path: "/api/v1/admin/resource-pools/:id", Authority: "admin:resource-pools::delete"},
	{Title: "资源池-实例查看", Path: "/api/v1/admin/resource-pools/:poolId/instances", Authority: "admin:resource-pools::instances:get"},
	{Title: "资源池-实例新建", Path: "/api/v1/admin/resource-pools/:poolId/instances", Authority: "admin:resource-pools::instances:post"},
	{Title: "服务实例-详情", Path: "/api/v1/admin/service-instances/:id", Authority: "admin:service-instances::get"},
	{Title: "服务实例-更新", Path: "/api/v1/admin/service-instances/:id", Authority: "admin:service-instances::put"},
	{Title: "服务实例-续费", Path: "/api/v1/admin/service-instances/:id/renew", Authority: "admin:service-instances::renew:post"},
	{Title: "用量记录-补录", Path: "/api/v1/admin/usage-records", Authority: "admin:usage-records:post"},
	// ---- 代理商 ----
	{Title: "代理商等级-查看", Path: "/api/v1/admin/reseller-levels", Authority: "admin:reseller-levels:get"},
	{Title: "代理商等级-维护", Path: "/api/v1/admin/reseller-levels", Authority: "admin:reseller-levels:post"},
	{Title: "代理商等级-删除", Path: "/api/v1/admin/reseller-levels/:id", Authority: "admin:reseller-levels::delete"},
	{Title: "代理商-审核通过", Path: "/api/v1/admin/resellers/:id/approve", Authority: "admin:resellers::approve:post"},
	{Title: "代理商-停用", Path: "/api/v1/admin/resellers/:id/disable", Authority: "admin:resellers::disable:post"},
	{Title: "代理商-审核驳回", Path: "/api/v1/admin/resellers/:id/reject", Authority: "admin:resellers::reject:post"},
	// ---- 工单与知识库 ----
	{Title: "AI知识库-查看", Path: "/api/v1/admin/ai/knowledge", Authority: "admin:ai:knowledge:get"},
	{Title: "知识库-新建", Path: "/api/v1/admin/kb/articles", Authority: "admin:kb:articles:post"},
	{Title: "知识库-更新", Path: "/api/v1/admin/kb/articles/:id", Authority: "admin:kb:articles::put"},
	{Title: "知识库-删除", Path: "/api/v1/admin/kb/articles/:id", Authority: "admin:kb:articles::delete"},
	{Title: "工单分类-查看", Path: "/api/v1/admin/ticket-categories", Authority: "admin:ticket-categories:get"},
	{Title: "工单分类-新建", Path: "/api/v1/admin/ticket-categories", Authority: "admin:ticket-categories:post"},
	{Title: "工单分类-更新", Path: "/api/v1/admin/ticket-categories/:id", Authority: "admin:ticket-categories::put"},
	{Title: "工单分类-删除", Path: "/api/v1/admin/ticket-categories/:id", Authority: "admin:ticket-categories::delete"},
	{Title: "工单-详情", Path: "/api/v1/admin/tickets/:id", Authority: "admin:tickets::get"},
	{Title: "工单-更新", Path: "/api/v1/admin/tickets/:id", Authority: "admin:tickets::put"},
	{Title: "工单-AI建议", Path: "/api/v1/admin/tickets/:id/ai-suggest", Authority: "admin:tickets::ai-suggest:post"},
	{Title: "工单-指派", Path: "/api/v1/admin/tickets/:id/assign", Authority: "admin:tickets::assign:post"},
	{Title: "工单-关闭", Path: "/api/v1/admin/tickets/:id/close", Authority: "admin:tickets::close:post"},
	{Title: "工单-回复", Path: "/api/v1/admin/tickets/:id/reply", Authority: "admin:tickets::reply:post"},
	// ---- 消息与通知 ----
	{Title: "公告与消息-新建", Path: "/api/v1/admin/messages", Authority: "admin:messages:post"},
	{Title: "公告与消息-详情", Path: "/api/v1/admin/messages/:id", Authority: "admin:messages::get"},
	{Title: "公告与消息-更新", Path: "/api/v1/admin/messages/:id", Authority: "admin:messages::put"},
	{Title: "公告与消息-删除", Path: "/api/v1/admin/messages/:id", Authority: "admin:messages::delete"},
	{Title: "通知渠道-新建", Path: "/api/v1/admin/notification-configs", Authority: "admin:notification-configs:post"},
	{Title: "通知渠道-详情", Path: "/api/v1/admin/notification-configs/:id", Authority: "admin:notification-configs::get"},
	{Title: "通知渠道-更新", Path: "/api/v1/admin/notification-configs/:id", Authority: "admin:notification-configs::put"},
	{Title: "通知渠道-删除", Path: "/api/v1/admin/notification-configs/:id", Authority: "admin:notification-configs::delete"},
	{Title: "推送记录-新建", Path: "/api/v1/admin/notification-push-records", Authority: "admin:notification-push-records:post"},
	{Title: "推送记录-详情", Path: "/api/v1/admin/notification-push-records/:id", Authority: "admin:notification-push-records::get"},
	{Title: "推送记录-更新", Path: "/api/v1/admin/notification-push-records/:id", Authority: "admin:notification-push-records::put"},
	{Title: "推送记录-删除", Path: "/api/v1/admin/notification-push-records/:id", Authority: "admin:notification-push-records::delete"},
	{Title: "通知模板-新建", Path: "/api/v1/admin/notification-templates", Authority: "admin:notification-templates:post"},
	{Title: "通知模板-详情", Path: "/api/v1/admin/notification-templates/:id", Authority: "admin:notification-templates::get"},
	{Title: "通知模板-更新", Path: "/api/v1/admin/notification-templates/:id", Authority: "admin:notification-templates::put"},
	{Title: "通知模板-删除", Path: "/api/v1/admin/notification-templates/:id", Authority: "admin:notification-templates::delete"},
	// ---- 官网内容 ----
	{Title: "接口文档-查看", Path: "/api/v1/admin/docs-swagger", Authority: "admin:docs-swagger:get"},
	{Title: "开发文档-详情", Path: "/api/v1/admin/docs/:name", Authority: "admin:docs::get"},
	{Title: "官网新闻-查看", Path: "/api/v1/admin/site/articles", Authority: "admin:site:articles:get"},
	{Title: "官网新闻-维护", Path: "/api/v1/admin/site/articles", Authority: "admin:site:articles:post"},
	{Title: "官网新闻-删除", Path: "/api/v1/admin/site/articles/:id", Authority: "admin:site:articles::delete"},
	{Title: "官网轮播-查看", Path: "/api/v1/admin/site/banners", Authority: "admin:site:banners:get"},
	{Title: "官网轮播-维护", Path: "/api/v1/admin/site/banners", Authority: "admin:site:banners:post"},
	{Title: "官网轮播-删除", Path: "/api/v1/admin/site/banners/:id", Authority: "admin:site:banners::delete"},
	{Title: "官网首页区块-维护", Path: "/api/v1/admin/site/blocks", Authority: "admin:site:blocks:post"},
	{Title: "官网首页区块-删除", Path: "/api/v1/admin/site/blocks/:id", Authority: "admin:site:blocks::delete"},
	{Title: "官网站点配置-保存", Path: "/api/v1/admin/site/configs", Authority: "admin:site:configs:put"},
	{Title: "官网解决方案-查看", Path: "/api/v1/admin/site/solutions", Authority: "admin:site:solutions:get"},
	{Title: "官网解决方案-维护", Path: "/api/v1/admin/site/solutions", Authority: "admin:site:solutions:post"},
	{Title: "官网解决方案-删除", Path: "/api/v1/admin/site/solutions/:id", Authority: "admin:site:solutions::delete"},
	{Title: "官网模板-删除", Path: "/api/v1/admin/site/templates/:id", Authority: "admin:site:templates::delete"},
	{Title: "官网模板-启用", Path: "/api/v1/admin/site/templates/:id/activate", Authority: "admin:site:templates::activate:post"},
	{Title: "官网模板-保存配置", Path: "/api/v1/admin/site/templates/:id/config", Authority: "admin:site:templates::config:put"},
	{Title: "官网模板-上传", Path: "/api/v1/admin/site/templates/upload", Authority: "admin:site:templates:upload:post"},
	{Title: "官网配图-上传", Path: "/api/v1/admin/site/upload", Authority: "admin:site:upload:post"},
	// ---- 报表与洞察 ----
	{Title: "客户健康分-总览", Path: "/api/v1/admin/health/summary", Authority: "admin:health:summary:get"},
	{Title: "客户健康分-登记跟进", Path: "/api/v1/admin/health/tenants/:id/follow-up", Authority: "admin:health:tenants::follow-up:post"},
	{Title: "客户健康分-趋势", Path: "/api/v1/admin/health/tenants/:id/trend", Authority: "admin:health:tenants::trend:get"},
	{Title: "资源洞察-总览", Path: "/api/v1/admin/insight/summary", Authority: "admin:insight:summary:get"},
	{Title: "经营报表-日报", Path: "/api/v1/admin/reports/daily", Authority: "admin:reports:daily:get"},
	{Title: "经营报表-MRR", Path: "/api/v1/admin/reports/mrr", Authority: "admin:reports:mrr:get"},
	{Title: "经营报表-支付方式分布", Path: "/api/v1/admin/reports/pay-methods", Authority: "admin:reports:pay-methods:get"},
	{Title: "经营报表-趋势", Path: "/api/v1/admin/reports/trend", Authority: "admin:reports:trend:get"},
	{Title: "服务状态-组件维护", Path: "/api/v1/admin/status/components", Authority: "admin:status:components:post"},
	{Title: "服务状态-组件删除", Path: "/api/v1/admin/status/components/:id", Authority: "admin:status:components::delete"},
	{Title: "服务状态-事件查看", Path: "/api/v1/admin/status/incidents", Authority: "admin:status:incidents:get"},
	{Title: "服务状态-事件发布", Path: "/api/v1/admin/status/incidents", Authority: "admin:status:incidents:post"},
	{Title: "服务状态-事件进展", Path: "/api/v1/admin/status/incidents/:id/update", Authority: "admin:status:incidents::update:post"},
	// ---- 系统管理 ----
	{Title: "系统配置-新建", Path: "/api/v1/admin/config", Authority: "admin:config:post"},
	{Title: "系统配置-更新", Path: "/api/v1/admin/config", Authority: "admin:config:put"},
	{Title: "系统配置-详情", Path: "/api/v1/admin/config/:key", Authority: "admin:config::get"},
	{Title: "系统配置-删除", Path: "/api/v1/admin/config/:key", Authority: "admin:config::delete"},
	{Title: "导入导出-导出", Path: "/api/v1/admin/data/export", Authority: "admin:data:export:post"},
	{Title: "导入导出-导入", Path: "/api/v1/admin/data/import", Authority: "admin:data:import:post"},
	{Title: "导入导出-导入预览", Path: "/api/v1/admin/data/import/preview", Authority: "admin:data:import:preview:post"},
	{Title: "导入导出-字段结构", Path: "/api/v1/admin/data/schema", Authority: "admin:data:schema:get"},
	{Title: "导入导出模板-新建", Path: "/api/v1/admin/data/template", Authority: "admin:data:template:post"},
	{Title: "导入导出模板-更新", Path: "/api/v1/admin/data/template", Authority: "admin:data:template:put"},
	{Title: "导入导出模板-详情", Path: "/api/v1/admin/data/template/:id", Authority: "admin:data:template::get"},
	{Title: "导入导出模板-删除", Path: "/api/v1/admin/data/template/:id", Authority: "admin:data:template::delete"},
	{Title: "数据字典-维护", Path: "/api/v1/admin/dict", Authority: "admin:dict:post"},
	{Title: "登录记录-详情", Path: "/api/v1/admin/login-records/:id", Authority: "admin:login-records::get"},
	{Title: "登录记录-删除", Path: "/api/v1/admin/login-records/:id", Authority: "admin:login-records::delete"},
	{Title: "操作日志-详情", Path: "/api/v1/admin/operation-records/:id", Authority: "admin:operation-records::get"},
	{Title: "操作日志-删除", Path: "/api/v1/admin/operation-records/:id", Authority: "admin:operation-records::delete"},
	{Title: "插件-保存配置", Path: "/api/v1/admin/plugins/:name/config", Authority: "admin:plugins::config:put"},
	{Title: "插件-停用", Path: "/api/v1/admin/plugins/:name/disable", Authority: "admin:plugins::disable:post"},
	{Title: "插件-启用", Path: "/api/v1/admin/plugins/:name/enable", Authority: "admin:plugins::enable:post"},
	{Title: "插件-配置项", Path: "/api/v1/admin/plugins/:name/options", Authority: "admin:plugins::options:get"},
	{Title: "插件-上游商品配置项预览", Path: "/api/v1/admin/plugins/:name/product-specs", Authority: "admin:plugins::product-specs:get"},
	{Title: "插件-同步镜像", Path: "/api/v1/admin/plugins/:name/sync-images", Authority: "admin:plugins::sync-images:post"},
	{Title: "初始化向导-标记改密完成", Path: "/api/v1/admin/setup/password-done", Authority: "admin:setup:password-done:post"},
	{Title: "初始化向导-状态", Path: "/api/v1/admin/setup/status", Authority: "admin:setup:status:get"},
}

// instanceConsole 管理端实例控制台（2026-08-31）：vmops 动词镜像 + 主机/开通/财务/改配/转移。
// 「查看登录密码」单独一个权限点，配给需要的客服角色即可，每次查看都会落 instance_action_logs。
var instanceConsole = []Menu{
	{Title: "商品-复制", Path: "/api/v1/admin/products/:id/clone", Authority: "admin:products::clone:post"},
	{Title: "实例控制台-电源操作", Path: "/api/v1/admin/service-instances/:id/power", Authority: "admin:service-instances::power:post"},
	{Title: "实例控制台-远端状态", Path: "/api/v1/admin/service-instances/:id/remote-status", Authority: "admin:service-instances::remote-status:get"},
	{Title: "实例控制台-快照列表", Path: "/api/v1/admin/service-instances/:id/snapshots", Authority: "admin:service-instances::snapshots:get"},
	{Title: "实例控制台-创建快照", Path: "/api/v1/admin/service-instances/:id/snapshots", Authority: "admin:service-instances::snapshots:post"},
	{Title: "实例控制台-删除快照", Path: "/api/v1/admin/service-instances/:id/snapshots/:name", Authority: "admin:service-instances::snapshots::delete"},
	{Title: "实例控制台-回滚快照", Path: "/api/v1/admin/service-instances/:id/snapshots/:name/rollback", Authority: "admin:service-instances::snapshots::rollback:post"},
	{Title: "实例控制台-备份列表", Path: "/api/v1/admin/service-instances/:id/backups", Authority: "admin:service-instances::backups:get"},
	{Title: "实例控制台-创建备份", Path: "/api/v1/admin/service-instances/:id/backups", Authority: "admin:service-instances::backups:post"},
	{Title: "实例控制台-恢复备份", Path: "/api/v1/admin/service-instances/:id/backups/restore", Authority: "admin:service-instances::backups:restore:post"},
	{Title: "实例控制台-删除备份", Path: "/api/v1/admin/service-instances/:id/backups/delete", Authority: "admin:service-instances::backups:delete:post"},
	{Title: "实例控制台-防火墙规则", Path: "/api/v1/admin/service-instances/:id/firewall", Authority: "admin:service-instances::firewall:get"},
	{Title: "实例控制台-添加防火墙规则", Path: "/api/v1/admin/service-instances/:id/firewall", Authority: "admin:service-instances::firewall:post"},
	{Title: "实例控制台-删除防火墙规则", Path: "/api/v1/admin/service-instances/:id/firewall/:pos", Authority: "admin:service-instances::firewall::delete"},
	{Title: "实例控制台-VNC 控制台", Path: "/api/v1/admin/service-instances/:id/console", Authority: "admin:service-instances::console:get"},
	{Title: "实例控制台-能力探测", Path: "/api/v1/admin/service-instances/:id/capabilities", Authority: "admin:service-instances::capabilities:get"},
	{Title: "实例控制台-监控曲线", Path: "/api/v1/admin/service-instances/:id/metrics-history", Authority: "admin:service-instances::metrics-history:get"},
	{Title: "实例控制台-系统镜像", Path: "/api/v1/admin/service-instances/:id/os-images", Authority: "admin:service-instances::os-images:get"},
	{Title: "实例控制台-重装系统", Path: "/api/v1/admin/service-instances/:id/reinstall", Authority: "admin:service-instances::reinstall:post"},
	{Title: "实例控制台-重置密码", Path: "/api/v1/admin/service-instances/:id/reset-password", Authority: "admin:service-instances::reset-password:post"},
	{Title: "实例控制台-救援系统", Path: "/api/v1/admin/service-instances/:id/rescue", Authority: "admin:service-instances::rescue:post"},
	{Title: "实例控制台-ISO 列表", Path: "/api/v1/admin/service-instances/:id/isos", Authority: "admin:service-instances::isos:get"},
	{Title: "实例控制台-挂载 ISO", Path: "/api/v1/admin/service-instances/:id/isos/attach", Authority: "admin:service-instances::isos:attach:post"},
	{Title: "实例控制台-卸载 ISO", Path: "/api/v1/admin/service-instances/:id/isos/detach", Authority: "admin:service-instances::isos:detach:post"},
	{Title: "实例控制台-IP 列表", Path: "/api/v1/admin/service-instances/:id/ips", Authority: "admin:service-instances::ips:get"},
	{Title: "实例控制台-绑定 IP", Path: "/api/v1/admin/service-instances/:id/ips", Authority: "admin:service-instances::ips:post"},
	{Title: "实例控制台-解绑 IP", Path: "/api/v1/admin/service-instances/:id/ips/detach", Authority: "admin:service-instances::ips:detach:post"},
	{Title: "实例控制台-设置反解", Path: "/api/v1/admin/service-instances/:id/rdns", Authority: "admin:service-instances::rdns:post"},
	{Title: "实例控制台-SSL 订单", Path: "/api/v1/admin/service-instances/:id/ssl", Authority: "admin:service-instances::ssl:get"},
	{Title: "实例控制台-SSL 验证信息", Path: "/api/v1/admin/service-instances/:id/ssl/challenge", Authority: "admin:service-instances::ssl:challenge:get"},
	{Title: "实例控制台-SSL 校验", Path: "/api/v1/admin/service-instances/:id/ssl/verify", Authority: "admin:service-instances::ssl:verify:post"},
	{Title: "实例控制台-SSL 证书", Path: "/api/v1/admin/service-instances/:id/ssl/certificate", Authority: "admin:service-instances::ssl:certificate:get"},
	{Title: "实例控制台-SSL 下载", Path: "/api/v1/admin/service-instances/:id/ssl/download", Authority: "admin:service-instances::ssl:download:get"},
	{Title: "实例控制台-主机信息", Path: "/api/v1/admin/service-instances/:id/host", Authority: "admin:service-instances::host:get"},
	{Title: "实例控制台-修改主机信息", Path: "/api/v1/admin/service-instances/:id/host", Authority: "admin:service-instances::host:put"},
	{Title: "实例控制台-查看登录密码", Path: "/api/v1/admin/service-instances/:id/credentials", Authority: "admin:service-instances::credentials:get"},
	{Title: "实例控制台-重试开通", Path: "/api/v1/admin/service-instances/:id/provision", Authority: "admin:service-instances::provision:post"},
	{Title: "实例控制台-手工激活", Path: "/api/v1/admin/service-instances/:id/activate", Authority: "admin:service-instances::activate:post"},
	{Title: "实例控制台-拉取信息", Path: "/api/v1/admin/service-instances/:id/sync", Authority: "admin:service-instances::sync:post"},
	{Title: "实例控制台-开通任务", Path: "/api/v1/admin/service-instances/:id/tasks", Authority: "admin:service-instances::tasks:get"},
	{Title: "实例控制台-操作日志", Path: "/api/v1/admin/service-instances/:id/logs", Authority: "admin:service-instances::logs:get"},
	{Title: "实例控制台-插件动作列表", Path: "/api/v1/admin/service-instances/:id/actions", Authority: "admin:service-instances::actions:get"},
	{Title: "实例控制台-执行插件动作", Path: "/api/v1/admin/service-instances/:id/actions/:key", Authority: "admin:service-instances::actions::post"},
	{Title: "实例控制台-面板直达", Path: "/api/v1/admin/service-instances/:id/panel-url", Authority: "admin:service-instances::panel-url:get"},
	{Title: "实例控制台-修改财务字段", Path: "/api/v1/admin/service-instances/:id/billing", Authority: "admin:service-instances::billing:put"},
	{Title: "实例控制台-管理端改配", Path: "/api/v1/admin/service-instances/:id/change-specs", Authority: "admin:service-instances::change-specs:post"},
	{Title: "实例控制台-转移租户", Path: "/api/v1/admin/service-instances/:id/transfer", Authority: "admin:service-instances::transfer:post"},
	{Title: "实例控制台-关联订单", Path: "/api/v1/admin/service-instances/:id/related", Authority: "admin:service-instances::related:get"},
	{Title: "实例控制台-批量主机信息", Path: "/api/v1/admin/service-instance-hosts", Authority: "admin:service-instance-hosts:get"},
}
