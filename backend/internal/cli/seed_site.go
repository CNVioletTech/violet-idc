package cli

// 演示站的官网内容（smart seed --demo 的一部分）。
//
// 官网的原则是「没配就不显示、出厂不带虚构内容」——所以这些只在显式带 --demo 时灌，
// 给演示站、本地开发和前端联调用，生产部署（不带 --demo）一条都不会有。
// 内容与官网原型里的示例一致：三类商品、四屏轮播、六个解决方案、机房节点、新闻、帮助文档……
// 灌完打开官网，看到的就是「全部栏目都配了」的样子。
//
// 全部「不存在才插入」：重复执行不会覆盖已经改过的内容。

import (
	"context"
	"fmt"
	"log"
	"time"

	"Printf/backend_template/biz/handler/sitecms"

	"github.com/jackc/pgx/v5/pgxpool"
)

type demoProduct struct {
	Code, Name, Region, Line string
	Specs                    [4]string // CPU、内存、硬盘、带宽
	Price                    string
}

// seedSiteDemo 灌官网演示内容，返回商品数。
func seedSiteDemo(ctx context.Context, db *pgxpool.Pool) int {
	crtID := upsertID(ctx, db,
		`SELECT id FROM cloud_resource_types WHERE code = 'demo_vm'`, nil,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status)
		 VALUES ('demo_vm', '虚拟机', 'manual', 0, 1) RETURNING id`, nil)

	cats := []struct {
		Code, Name, Tagline string
		Products            []demoProduct
	}{
		{"demo-cloud", "云服务器", "KVM 虚拟化，SSD 存储，按月付费，下单后几分钟开通。适合建站、开发测试、小程序后端和中小型应用。\n分钟级开通，随时升级配置\n控制台自助重装、远程控制台\n支持快照与备份", []demoProduct{
			{"demo-hk-cn2", "香港 CN2 GIA", "香港", "CN2 GIA 回国 · 免备案", [4]string{"2 核", "2 GB", "40G SSD", "30 Mbps"}, "39"},
			{"demo-jp-tokyo", "日本东京", "日本", "BGP 国际 · 免备案", [4]string{"2 核", "4 GB", "50G SSD", "10 Mbps"}, "59"},
			{"demo-us-la", "美国洛杉矶 CN2", "美国", "CN2 GIA 回国 · 免备案", [4]string{"4 核", "8 GB", "80G SSD", "20 Mbps"}, "89"},
			{"demo-cn-bgp", "国内 BGP", "江苏宿迁", "BGP 多线 · 需实名", [4]string{"2 核", "4 GB", "50G SSD", "5 Mbps"}, "69"},
			{"demo-sg", "新加坡", "新加坡", "国际 BGP · 免备案", [4]string{"2 核", "2 GB", "40G SSD", "20 Mbps"}, "49"},
			{"demo-hk-bw", "香港大带宽", "香港", "BGP 国际 · 免备案", [4]string{"4 核", "8 GB", "100G SSD", "100 Mbps"}, "199"},
		}},
		{"demo-metal", "物理服务器", "独享整台物理机，性能无争抢，可选多 IP 和大带宽，适合数据库、大型游戏和高负载业务。\n独享硬件，性能稳定\nIPMI 远程管理\n支持定制配置", []demoProduct{
			{"demo-hk-metal", "香港独立服务器", "香港", "CN2 + 国际", [4]string{"E5-2680v4×2", "64 GB", "1T SSD", "100 Mbps"}, "899"},
			{"demo-us-metal", "美国独立服务器", "美国", "国际 BGP", [4]string{"E3-1230v3", "16 GB", "500G SSD", "100 Mbps"}, "399"},
			{"demo-jp-metal", "日本独立服务器", "日本", "BGP 国际", [4]string{"E5-2650v2×2", "32 GB", "480G SSD", "50 Mbps"}, "699"},
		}},
		{"demo-ddos", "高防服务器", "BGP 多线接入，单机防御 100G 起，CC 攻击智能清洗，被打不封机。\n100G–300G 防御可选\nCC 智能清洗\n攻击实时告警", []demoProduct{
			{"demo-cn-ddos", "国内高防", "江苏宿迁", "BGP 多线 · 300G 防御", [4]string{"8 核", "16 GB", "100G SSD", "20 Mbps"}, "1299"},
			{"demo-hk-ddos", "香港高防", "香港", "CN2 · 100G 防御", [4]string{"4 核", "8 GB", "80G SSD", "10 Mbps"}, "599"},
		}},
	}

	pid := map[string]int64{}
	var wl string // 官网商品白名单：只展示这三类，不把联调用的「计算」分类带上官网
	n := 0
	for ci, c := range cats {
		catID := upsertID(ctx, db,
			`SELECT id FROM product_categories WHERE code = $1`, []any{c.Code},
			`INSERT INTO product_categories (parent_id, name, code, sort_order, status)
			 VALUES (NULL, $1, $2, $3, 1) RETURNING id`, []any{c.Name, c.Code, ci + 1})
		for pi, p := range c.Products {
			// 简介：第一行是一句话介绍，后面四行「名称：值」在官网商品卡上显示成规格格子
			// 「地区：」那一行是商品卡的角标，也是产品列表页的地区筛选
			desc := fmt.Sprintf("%s\n地区：%s\nCPU：%s\n内存：%s\n硬盘：%s\n带宽：%s", p.Line, p.Region, p.Specs[0], p.Specs[1], p.Specs[2], p.Specs[3])
			id := upsertID(ctx, db,
				`SELECT id FROM products WHERE code = $1`, []any{p.Code},
				`INSERT INTO products (category_id, resource_type_id, name, code, description, billing_types,
				   setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
				 VALUES ($1, $2, $3, $4, $5, '["prepaid"]'::jsonb, '0', 1, 99, true, $6, 1) RETURNING id`,
				[]any{catID, crtID, p.Name, p.Code, desc, pi})
			upsertID(ctx, db,
				`SELECT id FROM pricing_plans WHERE product_id = $1 AND name = '标准计价'`, []any{id},
				`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
				 VALUES ($1, '标准计价', 'prepaid', 'monthly', $2::numeric, 'CNY', 10, 1) RETURNING id`, []any{id, p.Price})
			pid[p.Code] = id
			n++
		}
		if ci > 0 {
			wl += ","
		}
		wl += fmt.Sprintf(`{"id":%d,"name":%q,"tagline":%q,"products":[]}`, catID, c.Name, c.Tagline)
	}
	buy := func(code string) string { return fmt.Sprintf("/console/market/buy/%d", pid[code]) }

	block := func(key, name, title, payload string, sort int) {
		if _, err := db.Exec(ctx, `
			INSERT INTO site_blocks (block_key, name, title, payload, scope, sort, status, created_at, updated_at)
			VALUES ($1, $2, NULLIF($3,''), $4::jsonb, 'home', $5, 1, NOW(), NOW())
			ON CONFLICT (scope, block_key) DO NOTHING`, key, name, title, payload, sort); err != nil {
			log.Printf("官网演示内容块 %s 写入失败: %v", key, err)
		}
	}
	block("home_products", "官网商品", "", fmt.Sprintf(`{"limit":6,"categories":[%s],"hot":{"products":[%d,%d,%d,%d]},"featured":[]}`,
		wl, pid["demo-hk-cn2"], pid["demo-us-la"], pid["demo-hk-metal"], pid["demo-cn-ddos"]), 2)

	// ---- 首屏轮播（一条都没有时才灌）----
	var cnt int
	if db.QueryRow(ctx, `SELECT COUNT(*) FROM site_banners`).Scan(&cnt) == nil && cnt == 0 {
		banners := []struct{ Label, Title, Desc, Btn, Link, Theme string }{
			{"新用户专享", "香港 CN2 GIA\n云服务器", "三网回国直连，免备案，下单后几分钟自动开通；控制台里开关机、重装系统、远程控制台都能自己操作。\n2核2G · 30M 带宽\nCN2 GIA 回国\n免备案\n几分钟开通", "立即抢购", buy("demo-hk-cn2"), "console"},
			{"高防专区", "国内高防服务器\n300G 防御起", "BGP 多线接入，单机 300G 防御，CC 攻击智能清洗，游戏、直播、金融业务都能放心跑。\n8核16G · 20M\nBGP 多线\n300G 防御\n攻击不封机", "立即选购", buy("demo-cn-ddos"), "shield"},
			{"全球机房", "一个账户\n开通全球机房", "香港、日本、美国和国内机房统一在一个控制台管理，按地区选线路，出海和国内业务一起搞定。\n多个地区可选\n统一账单\n统一控制台", "查看全部产品", "/products.html", "network"},
			{"限时活动", "年终云上狂欢\n全场低至 5 折", "云服务器首月 5 折，物理机直降 30%，新用户注册再领 100 元代金券，活动商品库存有限。\n首月 5 折\n物理机 7 折\n100 元代金券", "查看活动", "/act/", "gift"},
		}
		for i, b := range banners {
			if _, err := db.Exec(ctx, `INSERT INTO site_banners (label, title, "describe", btn_text, btn_link, theme, sort, status, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 1, NOW(), NOW())`, b.Label, b.Title, b.Desc, b.Btn, b.Link, b.Theme, i+1); err != nil {
				log.Printf("官网演示轮播写入失败: %v", err)
			}
		}
	}

	// ---- 内容块 ----
	block("notice", "顶部公告条", "", `{"text":"年终云上狂欢：云服务器首月 5 折，物理机直降 30%","link_text":"立即查看","link":"/act/"}`, 20)
	block("hero_cards", "首屏快捷入口", "", `[{"icon":"icons-promo-1","title":"新人礼包","desc":"注册领 100 元代金券","link":"/act/"},{"icon":"icons-promo-2","title":"首单 5 折","desc":"云服务器首月可用","link":"/act/"},{"icon":"icons-promo-3","title":"推广返佣","desc":"推荐好友最高返 30%","link":"/act/"},{"icon":"icons-promo-5","title":"企业认证","desc":"认证后享企业专属价","link":"/act/"}]`, 0)
	block("stats", "数据指标", "", `[{"value":"12","suffix":"万+","label":"累计开通实例"},{"value":"3.6","suffix":"万","label":"服务客户"},{"value":"99.95","suffix":"%","label":"网络可用性"},{"value":"5","suffix":"分钟","label":"工单平均响应"}]`, 1)
	ends := time.Now().Add(10 * 24 * time.Hour).Format("2006-01-02 15:04")
	starts := time.Now().Format("2006-01-02 15:04")
	// 活动页可领取的优惠券：用演示数据里现成的两张（满减、折扣）
	coupons := "[]"
	if rows, err := db.Query(ctx, `SELECT id FROM coupon_templates WHERE status = 1 ORDER BY id LIMIT 3`); err == nil {
		ids := ""
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				if ids != "" {
					ids += ","
				}
				ids += fmt.Sprint(id)
			}
		}
		rows.Close()
		coupons = "[" + ids + "]"
	}
	rules := "活动时间以页面倒计时为准，结束后恢复原价。\n限量商品每个账户限购 1 台，仅限新购，不含续费和升级。\n优惠券每笔订单限用一张，不能叠加使用。\n活动订单可按服务条款申请退款，退款时已使用的优惠券不退还。\n发现刷单、批量注册等行为，平台有权取消订单和活动资格。"
	block("activities", "最新活动", "", fmt.Sprintf(`{"ends_at":%q,"starts_at":%q,"coupons":%s,"rules":%q,"tabs":[
		{"key":"sale","name":"限时秒杀","desc":"活动商品每人限购 1 台，库存抢完为止","items":[
		 {"key":"sale-1","tag":"限时活动","title":"年终云上狂欢","desc":"云服务器首月 5 折、物理机直降 30%%，新用户另送 100 元代金券。活动商品每人限购 1 台。","note":"","link":"","product_id":0,"content":"","products":[%d,%d,%d,%d]},
		 {"key":"sale-2","limit":200,"tag":"首月 5 折","title":"香港 CN2 GIA","desc":"2核2G · 40G SSD · 30M","note":"","link":"","product_id":%d},
		 {"key":"sale-3","limit":100,"tag":"6 折","title":"日本东京 BGP","desc":"2核4G · 50G SSD · 10M","note":"","link":"","product_id":%d},
		 {"key":"sale-4","limit":30,"tag":"7 折","title":"美国独立服务器","desc":"E3-1230v3 · 16G · 500G SSD","note":"","link":"","product_id":%d},
		 {"key":"sale-5","limit":50,"tag":"立减 300","title":"国内高防","desc":"8核16G · 300G 防御 · 20M","note":"","link":"","product_id":%d}]},
		{"key":"always","name":"长期福利","desc":"不限活动时间，随时可以参加","items":[
		 {"key":"always-1","tag":"推广","title":"推广返佣 30%%","desc":"把专属链接分享给朋友，对方每次付款你都有返佣，可提现。","note":"长期有效","link":"/console/","product_id":0},
		 {"key":"always-2","tag":"企业","title":"企业认证专享价","desc":"完成企业认证后享企业折扣，并支持对公转账和合同。","note":"长期有效","link":"/console/","product_id":0},
		 {"key":"always-3","tag":"年付","title":"年付 8 折","desc":"任意产品选一年时长自动打 8 折，三个月 95 折、半年 9 折。","note":"长期有效","link":"/products.html","product_id":0}]}]}`,
		ends, starts, coupons, rules, pid["demo-hk-cn2"], pid["demo-jp-tokyo"], pid["demo-us-metal"], pid["demo-cn-ddos"],
		pid["demo-hk-cn2"], pid["demo-jp-tokyo"], pid["demo-us-metal"], pid["demo-cn-ddos"]), 3)
	block("features", "为什么选择我们", "", `[{"icon":"icons-feature-1","title":"分钟级开通","desc":"付款后系统自动创建实例，几分钟就能远程登录，不用等人工处理。","tags":["自动开通","按月付费"]},{"icon":"icons-feature-2","title":"配置随心调","desc":"CPU、内存、硬盘、带宽按需选择，业务变大后在控制台直接升级。","tags":["弹性升级"]},{"icon":"icons-feature-3","title":"实时监控","desc":"CPU、内存、带宽和硬盘用量一目了然，超出阈值自动提醒。","tags":["用量图表","告警通知"]},{"icon":"icons-feature-4","title":"7×24 小时支持","desc":"工单、在线客服、电话全天有人值守，紧急问题优先处理。","tags":["工单","在线客服"]},{"icon":"icons-feature-5","title":"快照与备份","desc":"重装系统或升级前打个快照，出了问题一键回滚。","tags":["手动快照","自动备份"]},{"icon":"icons-feature-6","title":"账号安全","desc":"两步验证、登录记录和异地登录提醒，守住你的账号和服务器。","tags":["两步验证","登录记录"]}]`, 21)
	block("nodes", "机房节点", "", `[{"name":"香港 将军澳","abbr":"HK","line":"CN2 GIA","x":47.6,"y":46.5,"hub":true,"ping_url":""},{"name":"日本 东京","abbr":"JP","line":"BGP","x":54.6,"y":36.5},{"name":"美国 洛杉矶","abbr":"US","line":"CN2 GIA","x":77.5,"y":38},{"name":"江苏 宿迁","abbr":"CN","line":"BGP 多线","x":49.2,"y":36.5,"label_left":true},{"name":"新加坡","abbr":"SG","line":"国际 BGP","x":44.2,"y":61},{"name":"德国 法兰克福","abbr":"DE","line":"国际 BGP","x":15.5,"y":23}]`, 22)
	block("testimonials", "客户评价", "", `[{"who":"某游戏工作室","role":"运维负责人","quote":"开服三年一直用这里的香港高防，被打过几次都没掉线，工单基本几分钟就有人回。","product":"高防服务器"},{"who":"某跨境电商","role":"技术合伙人","quote":"独立站放在美国 CN2，国内同事管后台也不卡。一个账户管三个地区的机器，账单也清楚。","product":"云服务器"},{"who":"某软件公司","role":"CTO","quote":"测试环境按月开、用完就退，比自己买机器省事。控制台重装系统和远程控制台很好用。","product":"云服务器"}]`, 23)
	block("certs", "资质证书", "", `[{"short":"经营许可证","name":"增值电信业务经营许可证","desc":"IDC / ISP 业务"},{"short":"ICP 许可证","name":"ICP 经营许可证","desc":"互联网信息服务"},{"short":"等保三级","name":"等级保护三级备案","desc":"信息系统安全"},{"short":"ISO 27001","name":"ISO 27001 认证","desc":"信息安全管理体系"}]`, 24)
	block("os_images", "系统与应用", "", `[{"name":"Debian","versions":"12 / 11"},{"name":"Ubuntu","versions":"24.04 / 22.04"},{"name":"Rocky Linux","versions":"9 / 8"},{"name":"AlmaLinux","versions":"9"},{"name":"CentOS Stream","versions":"9"},{"name":"Windows Server","versions":"2022 / 2019"},{"name":"宝塔面板","versions":"预装镜像","color":"#20a53a"},{"name":"Docker","versions":"预装镜像"},{"name":"WordPress","versions":"预装镜像"}]`, 25)
	block("guarantees", "服务保障", "", `[{"icon":"icons-feature-4","title":"7×24 小时服务","desc":"工程师全天值守"},{"icon":"icons-feature-1","title":"分钟级开通","desc":"付款后自动交付"},{"icon":"icons-feature-6","title":"安全可靠","desc":"多重防护与备份"},{"icon":"icons-promo-2","title":"不满意可退","desc":"按规则申请退款"}]`, 26)
	block("help_cards", "帮助入口", "", `[{"icon":"icons-feature-3","title":"帮助文档","desc":"从开通、远程登录到建站的图文教程","link":"/help/","link_text":"查看文档"},{"icon":"icons-feature-4","title":"提交工单","desc":"技术问题交给工程师，平均 5 分钟响应","link":"/console/support/tickets","link_text":"去提交"},{"icon":"icons-feature-2","title":"联系我们","desc":"售前咨询、定制配置、商务合作","link":"/about.html#contact","link_text":"查看方式"}]`, 27)
	block("faqs", "常见问题", "", `[{"q":"下单后多久能用？","a":"付款成功后系统自动创建，一般 1–5 分钟开通，开通后在控制台能看到 IP 和登录密码。"},{"q":"海外机房需要备案吗？","a":"不需要。香港、日本、美国、新加坡机房的服务器都不用备案，开通当天就能上线网站。"},{"q":"支持哪些付款方式？","a":"支持在线支付和余额支付；企业用户可以对公转账，并在线申请发票。"},{"q":"买错了可以退款或换配置吗？","a":"新购后可按服务条款申请退款；配置不够用可以在控制台直接升级，补差价即可。"},{"q":"服务器被攻击了怎么办？","a":"普通机房会临时封堵被攻击的 IP；业务容易被打的话建议直接选高防服务器，攻击流量由机房清洗。"},{"q":"怎么申请发票？","a":"在控制台的发票管理里选择订单申请。"}]`, 28)
	block("friend_links", "友情链接", "", `[{"title":"示例链接一","url":"https://example.com"},{"title":"示例链接二","url":"https://example.com"}]`, 30)
	block("about_values", "关于我们 · 理念", "", `[{"title":"价格透明","desc":"所有价格公开标在页面上，续费同价，不做先低后高。"},{"title":"自动交付","desc":"下单、开通、升级、续费全流程自动化，不用等人工排期。"},{"title":"有人负责","desc":"7×24 小时值班，工单平均 5 分钟响应，问题跟到解决为止。"}]`, 32)
	block("about_timeline", "关于我们 · 发展历程", "", `[{"year":"2018","title":"公司成立","desc":"上线香港云服务器，服务第一批建站用户"},{"year":"2020","title":"拓展海外","desc":"新增日本东京、美国洛杉矶机房"},{"year":"2022","title":"高防上线","desc":"国内高防机房投产，单机 300G 防御"},{"year":"2024","title":"取得资质","desc":"获得增值电信业务经营许可证与等保三级备案"},{"year":"2026","title":"全球六地","desc":"新加坡、法兰克福机房投产"}]`, 33)

	// ---- 解决方案（一条都没有时才灌）----
	if db.QueryRow(ctx, `SELECT COUNT(*) FROM site_solutions`).Scan(&cnt) == nil && cnt == 0 {
		sols := []struct {
			Key, Name, Title, Desc, Advs, Pains string
			Rec                                 [3]string
		}{
			{"ecommerce", "电商", "电商解决方案", "大促流量来得快，商城、订单和支付都不能掉线。按业务拆分前台、后台和数据库，峰值前临时加配置，活动后再降回来，只为高峰那几天付费。",
				`[{"title":"峰值扛得住","desc":"大促前在控制台升级配置，活动结束降配，只为高峰付费"},{"title":"订单数据安全","desc":"数据库放独立服务器，每天自动快照，误操作可以回滚"},{"title":"跨境店铺不卡","desc":"独立站放香港或美国，国内同事访问后台走 CN2 线路"}]`, `[{"title":"大促一来就卡","desc":"平时够用的配置，活动流量一上来页面打不开、订单提交失败"},{"title":"数据不敢出错","desc":"订单和支付数据一旦丢失或错乱，损失直接算在自己头上"},{"title":"海外买家访问慢","desc":"服务器放国内，海外买家打开店铺要等好几秒"}]`, [3]string{"demo-hk-cn2", "demo-hk-metal", "demo-us-la"}},
			{"game", "游戏", "游戏开服解决方案", "各类联机游戏按玩家所在地区选机房；被攻击时由高防机房清洗流量，玩家不掉线，开新服几分钟就能上线。",
				`[{"title":"延迟低","desc":"按玩家地区选香港、国内 BGP 或日本机房"},{"title":"抗攻击","desc":"高防机房单机 300G 防御，CC 攻击智能清洗"},{"title":"开服快","desc":"控制台一键重装系统，几分钟换好环境"}]`, `[{"title":"玩家喊卡","desc":"机房离玩家太远，延迟一高就掉线、退游"},{"title":"一被攻击就停服","desc":"竞争对手打一波流量，普通机房直接封 IP"},{"title":"开新服太慢","desc":"每次开服都要重新装环境、调配置，耽误开服时间"}]`, [3]string{"demo-cn-ddos", "demo-hk-cn2", "demo-hk-metal"}},
			{"website", "建站", "网站建设解决方案", "个人博客、企业官网、小程序后端，一台 2核2G 就够起步；香港机房免备案，开通当天就能上线，访问量上来了再升级配置。",
				`[{"title":"起步成本低","desc":"2核2G 每月几十元，按月付费，不用一次投入"},{"title":"免备案","desc":"香港、日本、美国机房开通当天就能上线"},{"title":"环境现成","desc":"宝塔面板、Docker 预装镜像可选，不用自己搭"}]`, `[{"title":"不想一次投入太多","desc":"刚起步的网站访问量不大，买高配置是浪费"},{"title":"备案周期长","desc":"国内服务器要先备案，上线时间一拖就是几周"},{"title":"不会搭环境","desc":"装系统、配 Web 服务、装数据库，每一步都可能卡住"}]`, [3]string{"demo-hk-cn2", "demo-jp-tokyo", "demo-cn-bgp"}},
			{"overseas", "出海", "跨境出海解决方案", "独立站和店铺后台放在海外，离买家近；国内同事访问走 CN2 线路也不卡。多个地区的机器在一个账户里管理，一张账单结清。",
				`[{"title":"多地区可选","desc":"香港、日本、新加坡、美国、德国机房"},{"title":"回国线路好","desc":"CN2 GIA 线路，国内访问延迟低、晚高峰稳定"},{"title":"统一管理","desc":"一个账户管理全部地区的服务器和账单"}]`, `[{"title":"海外用户访问慢","desc":"服务器离用户远，页面加载慢，转化率上不去"},{"title":"国内管理不方便","desc":"机器在海外，国内同事登录后台又卡又慢"},{"title":"多地机器难管","desc":"不同地区找了不同服务商，账单和控制台各管各的"}]`, [3]string{"demo-us-la", "demo-sg", "demo-jp-tokyo"}},
			{"security", "安全", "安全防护解决方案", "容易被攻击的业务放高防机房，攻击流量在机房入口就被清洗掉；再配合控制台的登录保护和操作记录，从网络到账号都有对应的手段。",
				`[{"title":"抗 DDoS","desc":"100G–300G 防御可选，攻击发生时实时告警"},{"title":"账号有保护","desc":"两步验证、登录记录、异地登录提醒"},{"title":"数据可回滚","desc":"快照和备份随时恢复到之前的状态"}]`, `[{"title":"被打就断","desc":"普通机房遇到攻击只能封 IP，业务跟着中断"},{"title":"账号被盗","desc":"密码泄露后服务器被人登录，等发现时已经晚了"},{"title":"误操作无法挽回","desc":"删错文件、升级失败，没有备份只能重来"}]`, [3]string{"demo-cn-ddos", "demo-hk-ddos", "demo-hk-metal"}},
			{"enterprise", "企业", "企业上云解决方案", "企业官网、OA、ERP 这些内部系统迁到云上，不用再自己维护机房。对公转账、合同和发票都能在线办理，认证后有专人对接。",
				`[{"title":"对公付款","desc":"支持对公转账和线下汇款，到账后自动入账"},{"title":"合同发票","desc":"合同与发票在线申请，流程留痕"},{"title":"专人对接","desc":"企业认证后分配专属客户经理"}]`, `[{"title":"自建机房成本高","desc":"买设备、租机柜、请人维护，每一项都是固定开销"},{"title":"付款流程走不通","desc":"公司要对公转账、要合同、要发票，很多平台只支持个人支付"},{"title":"出了问题找不到人","desc":"工单排队几小时没人回，业务等不起"}]`, [3]string{"demo-cn-bgp", "demo-hk-metal", "demo-hk-bw"}},
		}
		for i, s := range sols {
			if _, err := db.Exec(ctx, `INSERT INTO site_solutions (solution_key, name, title, description, points, advantages, product_ids, pains, sort, status, created_at, updated_at)
				VALUES ($1, $2, $3, $4, '[]'::jsonb, $5::jsonb, $6::jsonb, $7::jsonb, $8, 1, NOW(), NOW())`,
				s.Key, s.Name, s.Title, s.Desc, s.Advs, fmt.Sprintf("[%d,%d,%d]", pid[s.Rec[0]], pid[s.Rec[1]], pid[s.Rec[2]]), s.Pains, i+1); err != nil {
				log.Printf("官网演示解决方案写入失败: %v", err)
			}
		}
	}

	// ---- 新闻（一篇都没有时才灌）----
	if db.QueryRow(ctx, `SELECT COUNT(*) FROM site_articles`).Scan(&cnt) == nil && cnt == 0 {
		arts := []struct {
			Cat, Title, Sum, Body string
			Days                  int
			Pin                   bool
		}{
			{"产品动态", "洛杉矶机房扩容完成，新增 CN2 GIA 大带宽机型", "洛杉矶机房新增两个机柜区，上架 100M 大带宽机型，老用户可以在控制台直接升级带宽。", "<p>这次扩容之后，洛杉矶机房的可售机柜数量增加了一倍，回国线路继续走 CN2 GIA，晚高峰也能保持稳定。</p><h2>新增了什么</h2><ul><li>新增两个机柜区，热门配置不再缺货</li><li>新上架大带宽机型，带宽可选 50M、100M</li></ul><h2>老用户怎么升级</h2><p>在控制台的「升级配置」里直接调高带宽，补差价后立即生效，不需要迁移数据，IP 也不会变。</p>", 6, true},
			{"活动资讯", "年终云上狂欢，全场低至 5 折", "云服务器首月 5 折、物理机直降 30%，新用户注册再领 100 元代金券。", "<p>活动商品每人限购 1 台，库存抢完为止。</p>", 2, false},
			{"网站公告", "香港机房部分 IP 段维护通知", "本周五凌晨 2:00–4:00 对香港将军澳机房部分 IP 段做线路割接，期间可能有 1–2 次秒级闪断。", "<p>受影响的用户会另外收到站内信通知。</p>", 4, false},
			{"网站公告", "关于实名认证升级的说明", "按监管要求，购买国内机房产品需要完成实名认证；海外机房不受影响。", "<p>认证一般几分钟内通过。</p>", 8, false},
			{"活动资讯", "推荐好友返佣比例上调到 30%", "好友每次续费都有返佣，佣金可以提现也可以直接抵扣订单。", "<p>在控制台的推广中心获取专属链接。</p>", 16, false},
			{"产品动态", "东京机房新增 IPv6 支持", "东京机房全部云服务器免费分配 IPv6 地址段，老机器在控制台点一下就能开启。", "<p>开启后不影响现有 IPv4 地址。</p>", 30, false},
			{"网站公告", "工单系统升级完成", "新工单系统支持上传截图、按服务器关联工单，回复后会同时发站内信和邮件提醒。", "<p>历史工单已全部迁移。</p>", 14, false},
			{"活动资讯", "年付 8 折长期有效", "任意产品选一年时长自动打 8 折，三个月 95 折、半年 9 折。", "<p>续费同样适用。</p>", 36, false},
		}
		for _, a := range arts {
			if _, err := db.Exec(ctx, `INSERT INTO site_articles (category, title, summary, content, published_at, pinned, status, created_at, updated_at)
				VALUES ($1, $2, $3, $4, NOW() - ($5 || ' days')::interval, $6, 1, NOW(), NOW())`, a.Cat, a.Title, a.Sum, a.Body, fmt.Sprint(a.Days), a.Pin); err != nil {
				log.Printf("官网演示新闻写入失败: %v", err)
			}
		}
	}

	// ---- 帮助文档（知识库一篇都没有时才灌）----
	if db.QueryRow(ctx, `SELECT COUNT(*) FROM kb_articles WHERE deleted_at IS NULL`).Scan(&cnt) == nil && cnt == 0 {
		kb := [][3]string{
			{"新手入门", "如何购买第一台云服务器", "# 第一步：注册并登录\n\n用手机号或邮箱注册，登录后进入控制台。\n\n# 第二步：选择配置\n\n在商品目录里选好机房、配置和时长，价格会实时计算。\n\n# 第三步：付款\n\n付款成功后系统自动开通，一般几分钟内就能在控制台看到服务器。"},
			{"新手入门", "远程登录 Linux 服务器", "在控制台的实例详情页可以看到 IP 和初始密码。\n\n用任意 SSH 客户端连接即可；也可以直接用控制台里的**网页远程控制台**，不需要装软件。"},
			{"新手入门", "远程登录 Windows 服务器", "用系统自带的「远程桌面连接」，填入服务器 IP 和管理员密码。"},
			{"购买与付款", "支持哪些付款方式", "支持在线支付和账户余额支付。\n\n企业用户可以对公转账，到账后自动入账。"},
			{"购买与付款", "续费与到期规则", "到期前会通过站内信、邮件提醒。\n\n开启自动续费后，到期时自动从余额扣款。"},
			{"服务器管理", "重装系统与更换镜像", "在实例详情页点「重装系统」，选择新的镜像即可。\n\n**重装会清空系统盘数据**，请先备份。"},
			{"服务器管理", "升级配置", "在实例详情页点「升级配置」，补差价后立即生效。"},
			{"服务器管理", "重置密码", "在实例详情页点「修改密码」。部分系统需要重启后生效。"},
			{"账户与安全", "开启两步验证", "在个人中心的安全设置里开启，之后登录需要额外输入动态验证码。"},
		}
		for i, k := range kb {
			if _, err := db.Exec(ctx, `INSERT INTO kb_articles (category, title, content, sort_order, status, created_at, updated_at)
				VALUES ($1, $2, $3, $4, 1, NOW(), NOW())`, k[0], k[1], k[2], i+1); err != nil {
				log.Printf("官网演示帮助文档写入失败: %v", err)
			}
		}
	}

	// ---- 站点信息：只填空着的（先保证这些键存在：它们平时是服务启动时才补的）----
	sitecms.EnsureConfigDefaults(ctx, db)
	for k, v := range map[string]string{
		"contact.phone": "400-000-0000", "contact.email": "sales@example.com", "contact.workhours": "7×24 小时",
		"contact.address": "某省某市某区示例路 1 号示例大厦 10 层",
		"company.intro":   "这是一个演示站点。这里的公司简介、客户评价、数据指标都是示例内容，请在后台换成你自己的。\n我们相信买服务器应该像网购一样简单：价格写在页面上，下单后系统自动开通，日常操作在控制台里自己完成。",
		"footer.icp":      "某ICP备00000000号-1",
	} {
		if _, err := db.Exec(ctx, `UPDATE site_configs SET config_value = $2, updated_at = NOW() WHERE config_key = $1 AND COALESCE(config_value,'') = ''`, k, v); err != nil {
			log.Printf("官网演示站点信息 %s 写入失败: %v", k, err)
		}
	}
	log.Printf("官网演示内容就绪: %d 个商品、轮播、活动、解决方案、新闻、帮助文档与各栏目", n)
	return n
}
