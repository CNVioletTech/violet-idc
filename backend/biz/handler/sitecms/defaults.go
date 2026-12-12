package sitecms

import (
	"context"

	"Printf/backend_template/biz/service/authsetting"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

// 出厂站点配置项。
//
// 这张表是 KV 的，空表时后台「站点信息」页除了一个保存按钮什么都没有——
// 运营看不出该填哪些键，也没法凭空造一个键出来。所以启动时把出厂键补齐：
// 值一律留空由运营填，只保证「表单上有这些格子」。
//
// 补齐只补键：已存在的行绝不覆盖 config_value（那是运营填的），
// 但会同步 label/分组/排序/控件类型——这些属于代码侧的展示定义，升级时该跟着走。
var defaultConfigs = []struct {
	Key   string
	Label string
	Type  string // text/textarea/image/json/bool
	Group string
	Sort  int
	Value string
}{
	{"site.name", "站点名称", "text", "basic", 10, "紫薇 IDC 业务管理系统"},
	{"site.slogan", "站点标语", "text", "basic", 20, ""},
	{"site.logo", "站点 Logo", "image", "basic", 30, ""},
	// Logo 图里本身就带了站名时打开：官网顶栏/页脚、控制台左上角、登录页只放图片，
	// 不再在旁边重复一行文字站名。没配 Logo 时不生效（总得显示点什么）。
	{"site.logo_only", "Logo 已包含站名（隐藏文字）", "bool", "basic", 35, "false"},
	{"site.favicon", "浏览器图标", "image", "basic", 40, ""},
	// 品牌主色：登录页、用户端控制台、管理后台的默认主题色（官网和独立商店不受影响）。
	// 留空 = 控制台默认蓝（亮色 #2f54eb / 暗色 #0052d9，前端 styles/variables.scss）；
	// 用户在控制台「主题色」里自己选过的，以用户的为准。
	// 只收 #rrggbb，保存时归一化，见 normalizeConfigValue。
	{"site.brand_color", "品牌主色", "color", "basic", 37, ""},

	// 公司主体信息：页脚版权、发票抬头、合同与对外文案都用它，
	// 不配的话页脚只能显示站点名（或写死的开发商名字）。
	{"company.name", "公司全称", "text", "company", 10, ""},
	{"company.short_name", "公司简称", "text", "company", 20, ""},
	{"company.website", "公司官网", "text", "company", 30, ""},
	{"company.credit_code", "统一社会信用代码", "text", "company", 40, ""},
	{"company.founded_year", "成立年份", "text", "company", 50, ""},
	{"company.intro", "公司简介", "textarea", "company", 60, ""},

	{"contact.phone", "客服电话", "text", "contact", 10, ""},
	{"contact.email", "客服邮箱", "text", "contact", 20, ""},
	{"contact.qq", "客服 QQ", "text", "contact", 30, ""},
	{"contact.workhours", "服务时间", "text", "contact", 40, ""},
	{"contact.address", "公司地址", "text", "contact", 50, ""},

	{"footer.copyright", "版权信息", "text", "footer", 10, ""},
	{"footer.icp", "ICP 备案号", "text", "footer", 20, ""},
	{"footer.police", "公安备案号", "text", "footer", 30, ""},
	{"footer.links", "页脚链接（JSON）", "json", "footer", 40, ""},

	// 功能开关：关掉的功能用户端不显示入口、不弹提示（后台入口照旧，历史数据不动）。
	// 值是 "true"/"false" 字符串——site_configs 一律存文本，前端按 value_type=bool 画成开关。
	{"features.realname", "实名认证", "bool", "features", 10, "true"},
	// 合规的全站默认（交付模块，biz/service/zone_policy）：可用区可以单独设置开 / 关，没设置的跟随这里。
	// 与上面的 features.realname 无关——那个只管实名入口显示不显示。出厂一律关：老站点升级后下单行为不变。
	// 这一步只有「强制实名」会拦客户自助下单（商业版）；备案、IP 白名单只在选购页提示。
	{"compliance.realname_required", "强制实名（全站默认，可在可用区覆盖）", "bool", "features", 12, "false"},
	{"compliance.icp_required", "需要备案（全站默认，可在可用区覆盖）", "bool", "features", 32, "false"},
	{"compliance.ip_whitelist", "IP 白名单（全站默认，可在可用区覆盖）", "bool", "features", 34, "false"},
	{"features.invoice", "发票管理", "bool", "features", 20, "true"},
	{"features.icp", "备案申请", "bool", "features", 30, "true"},
	// 打开后官网上的选购入口（「全部产品」、商品卡片、解决方案里的「立即购买」）改走 /shop：
	// 启用了自己上传的商店模板就进模板，没启用时 /shop 还是回控制台选购页。默认关，老站点行为不变。
	// 后台「模板管理 → 独立商店」上也有这个开关（同一个键）。
	{"shop.entry_template", "官网选购入口使用商店模板", "bool", "features", 90, "false"},
	{"features.contract", "合同管理", "bool", "features", 40, "true"},
	{"features.reseller", "代理商中心", "bool", "features", 50, "true"},

	// 控制台：登录后落在哪、默认语言、登录页背景与公告、页脚链接与客服入口
	{"console.user_home", "用户端登录后首页", "text", "console", 10, ""},
	{"console.default_lang", "默认语言（zh_CN / en）", "text", "console", 20, ""},
	{"login.background", "登录页背景图", "image", "console", 30, ""},
	{"login.notice", "登录页公告", "textarea", "console", 40, ""},
	// 登录页左侧品牌区标语下方的卖点，最多 3 条：[{"title":"…","desc":"…"}]。留空不显示。
	{"login.selling_points", "登录页卖点", "json", "console", 35, ""},
	{"console.footer_links", "控制台页脚链接（JSON）", "json", "console", 50, ""},
	{"console.service_entry", "客服入口（电话 / QQ / 链接）", "text", "console", 60, ""},
	// 客户控制台实例详情「网络与防火墙」页顶部风险提示里的「查看教程」链接（2.6.1 #110 A13）。
	// 留空 = 只显示提示、不显示链接。只收 http(s) 完整地址，见 normalizeConfigValue。
	{"console.firewall_guide_url", "安全组 / 防火墙配置教程链接", "text", "console", 70, ""},

	// 菜单定制：后台与用户端菜单的改名/隐藏/排序/自定义链接，整份 JSON 一个键。
	// 分组 menu 不在「站点信息」页里画（那页会把它当大文本框），由「菜单定制」页维护。
	{"menu.custom", "菜单定制（JSON）", "json", "menu", 10, ""},

	{"seo.title", "SEO 标题", "text", "seo", 10, ""},
	{"seo.keywords", "SEO 关键词", "text", "seo", 20, ""},
	{"seo.description", "SEO 描述", "textarea", "seo", 30, ""},
}

// RegisterDefaultConfig 追加一条出厂站点配置项（功能模块在 init 时调用，
// 见 internal/app/commercial_modules.go）。只能在启动前调用；重复 key 忽略。
func RegisterDefaultConfig(key, label, valueType, group string, sort int, value string) {
	for _, d := range defaultConfigs {
		if d.Key == key {
			return
		}
	}
	defaultConfigs = append(defaultConfigs, struct {
		Key   string
		Label string
		Type  string
		Group string
		Sort  int
		Value string
	}{key, label, valueType, group, sort, value})
}

// EnsureConfigDefaults 补齐出厂站点配置项（幂等）。
// 失败只记日志：少几个配置格子不该让服务起不来。
func EnsureConfigDefaults(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	for _, d := range defaultConfigs {
		if _, err := db.Exec(ctx, `
			INSERT INTO site_configs (config_key, config_value, value_type, config_group, label, sort, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, NOW(), NOW())
			ON CONFLICT (config_key) DO UPDATE SET
			  value_type   = EXCLUDED.value_type,
			  config_group = EXCLUDED.config_group,
			  label        = EXCLUDED.label,
			  sort         = EXCLUDED.sort,
			  updated_at   = NOW()`,
			d.Key, d.Value, d.Type, d.Group, d.Label, d.Sort); err != nil {
			hlog.CtxWarnf(ctx, "[SITECMS] 出厂站点配置补齐失败 key=%s: %v", d.Key, err)
		}
	}
	// 登录注册设置（config_group=auth）：同一张表，出厂值由 authsetting 声明，
	// remark 放说明文字给后台页面当提示。
	for _, d := range authsetting.Defaults() {
		if _, err := db.Exec(ctx, `
			INSERT INTO site_configs (config_key, config_value, value_type, config_group, label, remark, sort, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
			ON CONFLICT (config_key) DO UPDATE SET
			  value_type   = EXCLUDED.value_type,
			  config_group = EXCLUDED.config_group,
			  label        = EXCLUDED.label,
			  remark       = EXCLUDED.remark,
			  sort         = EXCLUDED.sort,
			  updated_at   = NOW()`,
			d.Key, d.Value, d.Type, authsetting.Group, d.Label, d.Help, d.Sort); err != nil {
			hlog.CtxWarnf(ctx, "[SITECMS] 登录注册设置补齐失败 key=%s: %v", d.Key, err)
		}
	}
}

// defaultBanners 2.5.0.0 之前出厂种进库的三张演示轮播；Media 是旧模板自带的背景视频路径。
// 现在只用来在升级时认出并清掉它们，见 CleanupLegacyDemoContent。
var defaultBanners = []struct{ Label, Title, Desc, Btn, Link, Theme, Media string }{
	{"安全", "云上安全运营，挡在业务之外", "云原生安全能力覆盖主机、网络与数据，7×24 小时持续检测，响应更快一步。", "开启检测", "#solutions", "shield", "/assets/video/hero-1.mp4"},
	{"新品", "一朵云，连接每一次增长", "覆盖全球的高性能云服务器，分钟级交付弹性算力。新用户上云低至 29 元/月。", "立即选购", "#cloud-services", "console", "/assets/video/hero-2.mp4"},
	{"数据", "让每一份数据，即刻产生价值", "流批一体的实时湖仓平台，统一治理、分析与服务，让业务决策始终快人一步。", "免费体验", "#solutions", "network", "/assets/video/hero-3.mp4"},
}

// defaultActivitiesPayload 2.5.0.0 之前出厂种进库的「最新活动」演示内容（升级清理用）。
// 结构：tabs[] = {key, name, desc, more_link, items[] = {tag, status, title, desc, note, link, product_id}}；
// 每个 tab 第一条是大卡。site-bind.js 与后台「首页装修 → 最新活动」按此读写。
const defaultActivitiesPayload = `{"tabs":[
{"key":"featured","name":"精选活动","desc":"近期值得关注的产品与技术活动","more_link":"/act/index.html#featured","items":[
 {"tag":"限时权益","status":"重点推荐","title":"云上新程计划","desc":"面向首次上云用户，提供计算、存储与数据库组合权益。","note":"08.01 — 08.31","link":"/act/new-journey.html","product_id":0},
 {"tag":"产品体验","status":"持续开放","title":"数据库体验季","desc":"覆盖迁移、备份和性能诊断，快速验证业务适配效果。","note":"长期开放","link":"/act/detail.html?key=database-season","product_id":0},
 {"tag":"全球业务","status":"持续开放","title":"全球加速专场","desc":"从节点选择到链路优化，了解跨地域业务部署方式。","note":"08.12 开启","link":"/act/detail.html?key=global-acceleration","product_id":0}]},
{"key":"offers","name":"优惠专区","desc":"按上云阶段选择合适的产品权益","more_link":"/act/index.html#offers","items":[
 {"tag":"新客专享","status":"重点推荐","title":"云服务器首购专区","desc":"多规格计算资源灵活选择，满足建站、开发与轻量业务部署。","note":"长期开放","link":"/act/server-first-purchase.html","product_id":0},
 {"tag":"企业权益","status":"持续开放","title":"企业上云组合包","desc":"组合计算、网络与安全服务，为业务上线准备完整基础配置。","note":"按需申请","link":"/act/detail.html?key=enterprise-cloud-package","product_id":0},
 {"tag":"迁移支持","status":"持续开放","title":"数据库迁移助力","desc":"提供迁移评估、工具试用和实施建议，降低业务切换风险。","note":"持续进行","link":"/act/detail.html?key=database-migration-support","product_id":0}]},
{"key":"tech","name":"技术活动","desc":"围绕架构实践与业务问题展开交流","more_link":"/#news","items":[
 {"tag":"线上公开课","status":"持续开放","title":"云原生应用稳定性实践","desc":"拆解容器化应用从发布、观测到故障处置的关键方法。","note":"容器 · 可观测 · DevOps","link":"/#news","product_id":0},
 {"tag":"技术沙龙","status":"持续开放","title":"实时数据平台建设","desc":"交流数据采集、计算、分析和服务链路的建设经验。","note":"湖仓 · 实时计算","link":"/#news","product_id":0},
 {"tag":"行业专题","status":"持续开放","title":"云上安全合规治理","desc":"从资产梳理到持续运营，建立清晰可执行的安全体系。","note":"合规 · 风险治理","link":"/#news","product_id":0}]}
]}`

// defaultNavPayload 2.5.0.0 之前出厂种进库的顶栏导航（升级清理用）。以下是当时的说明：
// 顶栏导航的模板原文（homepage/index.html 的 .desktop-nav、
// 解决方案 / 开发者两个下拉、右侧文档/控制台、搜索热词）。结构见 webassets.NavConfig；
// 出厂种的就是官网现在长的样子，运营不改时官网一个字都不变。
// key 沿用模板 data-menu 的取值：子页靠它把「解决方案」等高亮（is-current）还回去。
const defaultNavPayload = `{"items":[
{"key":"activities","label":"最新活动","badge":"HOT","menu":"activities"},
{"key":"products","label":"产品","menu":"products"},
{"key":"solutions","label":"解决方案","menu":"groups","all_text":"全部解决方案","all_link":"/solution/index.html",
 "summary_title":"让技术落到业务现场","summary_desc":"围绕稳定、增长与合规要求构建行业架构。","groups":[
 {"title":"行业解决方案","desc":"深入业务现场，提供可落地的云上架构","more_text":"探索全部方案","more_link":"/solution/index.html#industry","style":"list","links":[
  {"title":"金融云","desc":"满足高可用、强监管与数据安全要求","badge":"银行 · 证券 · 保险","link":"/solution/finance.html"},
  {"title":"零售电商","desc":"支撑大促弹性、会员运营与全渠道增长","badge":"电商 · 门店 · 品牌","link":"/solution/retail.html"},
  {"title":"智能制造","desc":"连接生产数据，构建稳定工业平台","badge":"工厂 · 工业互联网","link":"/solution/manufacturing.html"},
  {"title":"音视频","desc":"提供低延迟、高并发的实时互动能力","badge":"直播 · 点播 · RTC","link":"/solution/media.html"},
  {"title":"游戏","desc":"覆盖研发、开服、运营和全球发行","badge":"手游 · 端游 · 出海","link":"/solution/game.html"},
  {"title":"政务与企业","desc":"兼顾业务连续性、合规与国产化需求","badge":"政务 · 企业服务","link":"/solution/government.html"}]},
 {"title":"通用场景方案","desc":"按业务目标快速组合产品与服务","more_text":"查看全部场景","more_link":"/solution/index.html#general","style":"list","links":[
  {"title":"全球业务加速","desc":"以全球节点和智能网络提升访问体验","badge":"全球部署 · 跨境加速","link":"/solution/global.html"},
  {"title":"数据上云与迁移","desc":"降低核心业务迁移过程中的中断风险","badge":"评估 · 迁移 · 容灾","link":"/solution/migration.html"},
  {"title":"云原生应用","desc":"以容器和微服务提升应用交付效率","badge":"容器 · 微服务 · DevOps","link":"/solution/cloudnative.html"},
  {"title":"安全合规建设","desc":"建立统一的云上安全防护与运营体系","badge":"等保 · 风险治理","link":"/solution/security.html"},
  {"title":"实时数据分析","desc":"打通采集、计算、分析与数据服务","badge":"湖仓 · 实时计算","link":"/solution/data.html"},
  {"title":"数据保护与容灾","desc":"建立可靠的备份、恢复与业务接管体系","badge":"备份 · 恢复 · 演练","link":"/solution/continuity.html"}]}]},
{"key":"infrastructure","label":"基础设施","link":"/#infrastructure","menu":"none"},
{"key":"cases","label":"客户案例","link":"/#cases","menu":"none"},
{"key":"developers","label":"开发者","menu":"groups","all_text":"开发者中心","all_link":"/#developers",
 "summary_title":"从第一行代码开始","summary_desc":"清晰的文档、工具与社区，让构建过程更顺畅。","groups":[
 {"title":"开发与构建","desc":"从接口查询到应用交付的常用工具","more_text":"查看开发者中心","more_link":"/#products","style":"icon","links":[
  {"title":"API 文档","desc":"查询产品接口、参数与返回说明","badge":"API","link":"/#products"},
  {"title":"SDK 与工具","desc":"覆盖常用语言的开发套件与命令行工具","badge":"SDK","link":"/#products"},
  {"title":"Cloud Studio","desc":"开箱即用的云端开发环境","badge":"IDE","link":"/#products"},
  {"title":"代码示例","desc":"面向常见业务场景的可运行示例","badge":"CLI","link":"/#products"},
  {"title":"快速入门","desc":"通过配置向导创建你的第一台云服务器","link":"/#products"}]},
 {"title":"学习与交流","desc":"获取技术内容、实践经验与服务支持","more_text":"查看全部资源","more_link":"/#news","style":"icon","links":[
  {"title":"产品文档","desc":"产品说明、最佳实践与常见问题","badge":"DOC","link":"/#news"},
  {"title":"动手实验室","desc":"在真实云环境中完成场景化实践","badge":"LAB","link":"/#news"},
  {"title":"开发者社区","desc":"技术分享、经验交流与问题讨论","badge":"COM","link":"/#news"},
  {"title":"技术支持","desc":"提交工单并获得专业技术协助","badge":"SUP","link":"/#support"}]}]},
{"key":"support","label":"服务支持","link":"/#support","menu":"none"}],
"search_keywords":["云服务器","对象存储","云数据库","全球加速"],
"docs":{"label":"文档","link":"/news.html"},
"console":{"label":"控制台","link":"/console/"}}`

// legacySectionBlocks 2.5.0.0 之前种进库的首页内容块（快捷入口、数据指标、各区块标题）。
var legacySectionBlocks = []struct{ Key, Title, Sub, Payload string }{
	{"hero_cards", "", "", `[{"icon":"server","title":"新品","desc":"边缘容器服务全球开放","link":"#products"},{"icon":"doc","title":"产品动态","desc":"数据库无忧迁移季开启","link":"#products"},{"icon":"chart","title":"技术直播","desc":"云原生架构实战公开课","link":"#solutions"},{"icon":"gift","title":"开发者计划","desc":"100 万元代金券免费领","link":"#support"}]`},
	{"stats", "", "", `[{"value":"30","suffix":"+","label":"全球地域","desc":""},{"value":"80","suffix":"+","label":"可用区","desc":""},{"value":"2,000","suffix":"+","label":"服务节点","desc":""},{"value":"99.995","suffix":"%","label":"服务可用性","desc":""}]`},
	{"cloud-services", "自主研发，安全可靠的云服务", "围绕计算、数据、网络与安全持续完善产品能力，为不同阶段的业务提供稳定支撑。", `{}`},
	{"products", "从第一台云主机，到全球化架构", "稳定、安全、开放的云产品组合，覆盖业务成长的每一个阶段。", `{}`},
	{"solutions", "稳定可靠的云服务，支撑关键业务持续增长", "深入行业场景，以成熟架构、产品能力与服务经验帮助企业稳步上云。", `{}`},
	{"infrastructure", "安全合规、高速稳定的基础设施建设", "遍布全球的基础设施节点，为用户提供快速稳定、智能可靠的服务。", `{}`},
	{"news-center", "新闻动态", "及时获取新闻中心、帮助公告和公告中心的最新内容。", `{}`},
	{"cases", "和优秀企业一起，走得更远", "服务超过 300 万客户，共同构建稳定增长的数字业务。", `{}`},
	{"support", "让可靠的云，成为业务增长的确定性", "注册即享新用户专属礼包，专业顾问全程协助上云。", `{}`},
}

// legacySolutions 2.5.0.0 之前种进库的三个演示解决方案。
var legacySolutions = []struct{ Key, Name, Title, Desc, Points string }{
	{"finance", "启衡金融", "核心交易系统完成同城双活升级", "通过多可用区部署、全链路监控和持续容灾演练，提升核心业务连续性与故障响应效率。", `["金融云架构","核心业务实践","99.998% 交易可用性","32 ms 平均响应"]`},
	{"securities", "云衡证券", "证券行情平台弹性扩容", "以弹性计算和高速网络支撑交易高峰，保障关键行情稳定分发。", `["行情与交易","客户业务实践","8× 峰值承载","41% 时延降低"]`},
	{"insurance", "安澜保险", "保险数据平台安全治理", "统一数据访问、审计和风险发现流程，强化云上数据安全管理。", `["数据安全","客户业务实践","70% 审计提效","24 h 风险响应"]`},
}

// CleanupLegacyDemoContent 清掉 2.5.0.0 之前出厂自带的演示内容（升级时用；新装的库里本来就没有）。
//
// 旧官网是一套带演示内容的静态模板，为了让后台「看得到官网上显示的东西」，以前启动时
// 会把模板原文种进库：三张轮播、一排快捷入口、四个数据指标、「最新活动」菜单、顶栏导航、
// 三个虚构客户的解决方案。新官网的原则是「没配就不显示、出厂不带虚构内容」，这些
// 留在库里会原样出现在新官网上（「服务超过 300 万客户」「启衡金融」……），所以清掉。
//
// **只删与出厂值一模一样的行**——运营改过一个字的都算他自己的内容，原样保留。
// 因此可以每次启动都跑：已经清过或被改过的，条件匹配不上，什么都不会发生。
// 2.5.0.0 起不再往库里种任何官网内容。
func CleanupLegacyDemoContent(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	removed := 0
	del := func(what, sql string, args ...any) {
		tag, err := db.Exec(ctx, sql, args...)
		if err != nil {
			hlog.CtxWarnf(ctx, "[SITECMS] 清理旧演示内容（%s）失败: %v", what, err)
			return
		}
		removed += int(tag.RowsAffected())
	}
	for _, b := range defaultBanners {
		del("轮播", `DELETE FROM site_banners WHERE label = $1 AND title = $2 AND "describe" = $3
			AND btn_text = $4 AND btn_link = $5 AND theme = $6 AND COALESCE(image_url,'') IN ('', $7)`,
			b.Label, b.Title, b.Desc, b.Btn, b.Link, b.Theme, b.Media)
	}
	for _, b := range legacySectionBlocks {
		del("内容块 "+b.Key, `DELETE FROM site_blocks WHERE scope = 'home' AND block_key = $1
			AND COALESCE(title,'') = $2 AND COALESCE(subtitle,'') = $3 AND payload = $4::jsonb`,
			b.Key, b.Title, b.Sub, b.Payload)
	}
	del("最新活动", `DELETE FROM site_blocks WHERE scope = 'home' AND block_key = 'activities' AND payload = $1::jsonb`, defaultActivitiesPayload)
	del("顶部导航", `DELETE FROM site_blocks WHERE scope = 'home' AND block_key = 'nav' AND payload = $1::jsonb`, defaultNavPayload)
	for _, sol := range legacySolutions {
		del("解决方案", `DELETE FROM site_solutions WHERE solution_key = $1 AND name = $2 AND title = $3
			AND description = $4 AND points = $5::jsonb`, sol.Key, sol.Name, sol.Title, sol.Desc, sol.Points)
	}
	if removed > 0 {
		hlog.CtxInfof(ctx, "[SITECMS] 已清理 %d 条 2.5.0.0 之前出厂自带的官网演示内容（只删未改动过的）", removed)
		InvalidateBootstrap()
	}
}
