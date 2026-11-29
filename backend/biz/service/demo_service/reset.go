// Package demo_service 演示站的数据重置。
//
// 演示站对外开放试用，访客会造出一堆注册用户、订单、实例、工单。
// 不清理的话几天后演示站就变成一个满是垃圾数据的样板间，
// 而且访客能翻到别的访客填的手机号邮箱。
package demo_service

import (
	"context"
	"fmt"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// keepTables 每日重置时**保留**的表：管理员、系统配置、商品目录、站点内容。
//
// 保留这些的用意是：重置之后演示站仍然是一个「配好了、能直接下单」的系统，
// 而不是一个「刚装完、什么都没有」的空壳——后者演示不了任何东西。
var keepTables = map[string]bool{
	// 迁移版本表，动了就等于毁库
	"migrations": true,
	// 管理端账号与权限
	"admins": true, "roles": true, "menus": true, "menu_forms": true,
	// 系统与插件配置
	"config": true, "plugins": true, "external_plugins": true, "wasm_plugins": true, "plugin_kv": true,
	"notification_config": true, "notification_templates": true,
	"notify_templates": true, "notify_event_settings": true,
	// 商品目录与定价
	"products": true, "product_categories": true, "product_addons": true,
	"pricing_plans": true, "pricing_items": true, "pricing_tiers": true,
	"spec_options": true, "spec_templates": true, "spec_rules": true,
	// 资源与开通侧的配置（注意 provisioner_accounts 带 tenant_id，是客户数据，不在此列）
	"cloud_resource_types": true, "cloud_images": true,
	"resource_pools": true, "resource_domains": true, "provisioner_endpoints": true,
	// 站点内容：官网、公告、文档、模板
	"site_articles": true, "site_banners": true, "site_blocks": true,
	"site_configs": true, "site_solutions": true, "site_templates": true,
	"announcements": true, "kb_articles": true, "data_templates": true,
	"ticket_categories": true,
	// 营销与财务口径配置（发放出去的 coupons 是客户数据，不在此列）
	"currencies": true, "exchange_rates": true, "tax_rates": true,
	"membership_levels": true, "reseller_levels": true, "level_product_discounts": true,
	"coupon_templates": true, "promotion_campaigns": true, "customer_groups": true,
	// 渠道码与平台只读 Key 是管理端配置（绑定关系 channel_bindings 是客户数据，在清理清单里）
	"channel_codes": true, "platform_api_keys": true,
	// 其它管理端配置
	"icp_filings": true, "status_components": true, "status_incidents": true,
	"risk_blacklists": true,
	// organizations 是管理端的组织架构（admins.organization_id 指向它），
	// 虽然表上带 tenant_id，但它是配置不是客户数据——清掉会把管理员的外键悬空。
	"organizations": true,
}

// wipeTables 每日重置时**清空**的表：访客在演示站里造出来的一切。
//
// 与 keepTables 一样写成显式清单，而不是「keep 之外全清」。
// 「全清」看着省事，但新加一张配置表就会被默默清掉，演示站第二天
// 少了一块功能、没人会想到是重置干的。两张清单都显式列出来之后，
// 没归类的表会在日志里被点名（见 ResetDemoData），归类漏了看得见。
var wipeTables = []string{
	// 账号与租户
	"users", "user_oauth", "tenants", "tenant_members", "tenant_messages", "tenant_message_hides",
	"tenant_notes", "tenant_notify_prefs", "tenant_health_scores",
	// 资金
	"asset_accounts", "asset_transactions", "transaction_records", "withdrawals",
	// 交易
	"orders", "order_items", "invoices", "invoice_items", "invoice_titles",
	"payments", "refunds", "contracts", "fapiao_requests",
	// 实例与用量
	"service_instances", "service_instance_configs", "service_instance_hosts",
	"instance_action_logs", "instance_metrics", "usage_records",
	"pricing_snapshots", "provision_tasks", "resource_instances", "provisioner_accounts",
	// 工单
	"tickets", "ticket_replies",
	// 营销：发放出去的券、推广、代理
	"coupons", "referrals", "referral_commissions", "resellers", "reseller_statements",
	"channel_bindings",
	// 购物车与站内信
	"cart_items", "messages",
	// 实名
	"real", "real_name_verifications",
	// 开放 API 与对外回调（都带 tenant_id）
	"api_keys", "oem_webhooks", "oem_webhook_deliveries",
	// oauth_apps 是访客在演示站注册的 OAuth2 应用，且外键指向 users；
	// users 被清而它不清的话，TRUNCATE 会因外键悬挂直接失败。
	"oauth_apps", "oauth_authorization_codes", "oauth_refresh_tokens",
	// 迁移向导的作业记录
	"migration_jobs", "migration_links", "legacy_records",
	// 各类日志
	"login_records", "operation_records", "api_call_logs", "platform_api_call_logs",
	"notification_logs", "notification_push_records", "log",
	"job_runs", "risk_events", "optimization_advices",
}

// ResetDemoData 清空演示站的访客数据，保留管理员与全部配置。
//
// 只在证书带 FeatureDemo 时执行；客户站上这个任务每天空转一次。
// 这道判断放在运行时而不是注册时：证书是会变的（续期、换版本），
// 注册时判一次会让「后来才变成演示站」的实例永远不清理。
func ResetDemoData(ctx context.Context) {
	if !license.DemoMode() {
		return
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}

	present, err := publicTables(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "[DEMO] 读取表清单失败，本次不重置: %v", err)
		return
	}

	// 库里真实存在、且被列为要清的表。按库里实际有的来取，
	// 是为了兼容微服务模式——那种部署下每个库只有实体子集。
	var targets []string
	for _, t := range wipeTables {
		if present[t] {
			targets = append(targets, t)
		}
	}
	// 两张清单都没覆盖到的表：不动它，但要说出来。
	var unclassified []string
	for t := range present {
		if keepTables[t] || contains(wipeTables, t) {
			continue
		}
		unclassified = append(unclassified, t)
	}
	if len(unclassified) > 0 {
		hlog.CtxWarnf(ctx, "[DEMO] 有 %d 张表既没列进保留清单也没列进清理清单，本次未处理：%s"+
			"（请在 demo_service 里归类，否则演示数据会越积越多）",
			len(unclassified), strings.Join(unclassified, ", "))
	}
	if len(targets) == 0 {
		return
	}

	// 一条 TRUNCATE 清掉全部目标表。
	//
	// 一次清完而不是逐表删，是因为这些表之间彼此有外键（订单↔实例↔账单）：
	// 逐表删就得排一个正确的删除顺序，排错一处就静默失败。TRUNCATE 一次
	// 列出所有表时，PostgreSQL 只检查「有没有**清单之外**的表引用它们」。
	//
	// 刻意不加 CASCADE：加了的话，任何一张引用了这些表的表都会被一起清空，
	// 而那很可能是一张我们要保留的配置表——演示站会莫名其妙少东西。
	// 不加 CASCADE 时清单不全就直接报错，是「响亮地失败」，正是想要的：
	// 错误信息会点名是哪张表引用了它，照着补进清单即可。
	stmt := "TRUNCATE TABLE " + strings.Join(quoteAll(targets), ", ") + " RESTART IDENTITY"
	if _, err := globals.DB.Pool.Exec(ctx, stmt); err != nil {
		hlog.CtxErrorf(ctx, "[DEMO] 重置失败（清单可能不全，按报错里的表名补进 wipeTables）: %v", err)
		return
	}
	hlog.CtxInfof(ctx, "[DEMO] 演示数据已重置：清空 %d 张表，管理员与全部配置保留", len(targets))
}

// publicTables 当前库里 public schema 下的普通表。
func publicTables(ctx context.Context) (map[string]bool, error) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT c.relname FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r' AND NOT c.relispartition`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool, 128)
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			out[name] = true
		}
	}
	return out, rows.Err()
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// quoteAll 表名加双引号：real、log 这类名字挨着 SQL 关键字，不引起来会解析出错。
// 表名全部来自本文件里的常量清单，不存在注入面。
func quoteAll(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, fmt.Sprintf("%q", n))
	}
	return out
}
