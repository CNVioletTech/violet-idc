package storefront

import "testing"

// 用原型里那套完整的示例内容渲染首页，给「和原型对比」用（SF_DUMP 时写出 home-demo.html）。
// 这些内容只在测试里，不进产品。
func demoPage() *Page {
	buy := func(id int64) string { return "/console/market/buy/" + string(rune('0'+id)) }
	P := func(id int64, name, desc, cat, price, tag string, specs ...string) Product {
		return Product{ID: id, Name: name, Desc: desc, Category: cat, Price: price, Cycle: "月", Tag: tag, URL: buy(id), Specs: specs}
	}
	cloud := []Product{
		P(1, "香港 CN2 GIA", "CN2 GIA 回国 · 免备案", "香港", "39", "热销", "CPU|2 核", "内存|2 GB", "硬盘|40G SSD", "带宽|30 Mbps"),
		P(2, "日本东京", "BGP 国际 · 免备案", "日本", "59", "", "CPU|2 核", "内存|4 GB", "硬盘|50G SSD", "带宽|10 Mbps"),
		P(3, "美国洛杉矶 CN2", "CN2 GIA 回国 · 免备案", "美国", "89", "新品", "CPU|4 核", "内存|8 GB", "硬盘|80G SSD", "带宽|20 Mbps"),
		P(4, "国内 BGP", "BGP 多线 · 需实名", "江苏宿迁", "69", "", "CPU|2 核", "内存|4 GB", "硬盘|50G SSD", "带宽|5 Mbps"),
		P(8, "新加坡", "国际 BGP · 免备案", "新加坡", "49", "", "CPU|2 核", "内存|2 GB", "硬盘|40G SSD", "带宽|20 Mbps"),
		P(9, "香港大带宽", "BGP 国际 · 免备案", "香港", "199", "", "CPU|4 核", "内存|8 GB", "硬盘|100G SSD", "带宽|100 Mbps"),
	}
	metal := []Product{
		P(5, "香港独立服务器", "CN2 + 国际", "香港", "899", "推荐", "CPU|E5-2680v4×2", "内存|64 GB", "硬盘|1T SSD", "带宽|100 Mbps"),
		P(6, "美国独立服务器", "国际 BGP", "美国", "399", "", "CPU|E3-1230v3", "内存|16 GB", "硬盘|500G SSD", "带宽|100 Mbps"),
		P(7, "日本独立服务器", "BGP 国际", "日本", "699", "", "CPU|E5-2650v2×2", "内存|32 GB", "硬盘|480G SSD", "带宽|50 Mbps"),
	}
	cats := []Category{
		{Key: "cloud", Name: "云服务器", Tagline: "KVM 虚拟化，SSD 存储，按月付费，下单后几分钟开通。适合建站、开发测试、小程序后端和中小型应用。", Products: cloud, MinPrice: "39",
			Points: []string{"分钟级开通，随时升级配置", "控制台自助重装、远程控制台", "支持快照与备份"}},
		{Key: "metal", Name: "物理服务器", Tagline: "独享整台物理机，性能无争抢，适合数据库、大型游戏和高负载业务。", Products: metal, MinPrice: "399",
			Points: []string{"独享硬件，性能稳定", "IPMI 远程管理", "支持定制配置"}},
		{Key: "ddos", Name: "高防服务器", Tagline: "BGP 多线接入，单机防御 100G 起，被打不封机。", Products: cloud[:2], MinPrice: "599",
			Points: []string{"100G–300G 防御可选", "CC 智能清洗", "攻击实时告警"}},
	}
	sh := Shell{
		Site: Site{Name: "示例云", Phone: "400-000-0000", Email: "sales@example.com", Hours: "7×24 小时",
			ICP: "某ICP备00000000号-1", Police: "某公网安备00000000000000号", CatalogURL: "/console/market/catalog", BuyURL: "/console/market/buy/"},
		Nav: []NavItem{{Label: "最新活动", Link: "/act/", Badge: "HOT"}, {Label: "产品与服务", Link: "/products.html", Mega: true}, {Label: "解决方案", Link: "/#solutions"},
			{Label: "全球节点", Link: "/#infrastructure"}, {Label: "帮助中心", Link: "/help/"}, {Label: "关于我们", Link: "/about.html"}},
		Categories: cats, Hot: []Product{cloud[0], cloud[2], metal[0]},
		DocsLink:   &Link{Title: "文档", URL: "/help/"},
		Guarantees: []Guarantee{{Title: "7×24 小时服务", Desc: "工程师全天值守"}, {Title: "分钟级开通", Desc: "付款后自动交付"}, {Title: "安全可靠", Desc: "多重防护与备份"}, {Title: "不满意可退", Desc: "按规则无理由退款"}},
		Footer: []FooterColumn{
			{Title: "产品", Links: []Link{{Title: "云服务器", URL: "/products.html"}, {Title: "物理服务器", URL: "/products.html"}, {Title: "高防服务器", URL: "/products.html"}}},
			{Title: "解决方案", Links: []Link{{Title: "电商", URL: "/solution/ecommerce.html"}, {Title: "游戏", URL: "/solution/game.html"}, {Title: "建站", URL: "/solution/website.html"}}},
			{Title: "支持与服务", Links: []Link{{Title: "帮助中心", URL: "/help/"}, {Title: "提交工单", URL: "/console/support/tickets"}, {Title: "新闻公告", URL: "/news.html"}}},
			{Title: "了解我们", Links: []Link{{Title: "公司简介", URL: "/about.html"}, {Title: "联系我们", URL: "/about.html"}}}},
		Links: []Link{{Title: "示例链接一", URL: "https://example.com"}, {Title: "示例链接二", URL: "https://example.com"}},
		CTA:   CTA{Title: "注册即领 100 元新人代金券", Sub: "云服务器、物理服务器、高防服务器，最低 ¥39/月起", Gift: true},
	}
	sol := func(key, name, title, desc, img string, pts ...Point) Solution {
		return Solution{Key: key, Name: name, Title: title, Desc: desc, Image: img, Points: pts, Products: []Product{cloud[0], metal[0], cloud[2]}}
	}
	h := &Home{
		Notice: &Link{Title: "双十二云上狂欢：云服务器首月 5 折，物理机直降 30%", Desc: "立即查看", URL: "/act/"},
		Slides: []Slide{
			{Tab: "香港 CN2 GIA", TabSub: "回国三网直连", Chip: "新用户专享", ChipHot: true, Title: "香港 CN2 GIA\n云服务器", Sub: "三网回国直连，免备案，下单后几分钟自动开通；控制台里开关机、重装系统、远程控制台都能自己操作。",
				Points: []string{"2核2G · 30M 带宽", "CN2 GIA 回国", "免备案", "几分钟开通"}, Price: "19.5", Cycle: "月", BtnText: "立即抢购", BtnLink: buy(1), Image: Image("hero-cloud", "")},
			{Tab: "高防服务器", TabSub: "300G 防御", Chip: "高防专区", Title: "国内高防服务器\n300G 防御起", Sub: "BGP 多线接入，单机 300G 防御，CC 攻击智能清洗，游戏、直播、金融业务都能放心跑。",
				Points: []string{"8核16G · 20M", "BGP 多线", "300G 防御", "攻击不封机"}, Price: "1299", Cycle: "月", BtnLink: buy(7), Image: Image("hero-shield", "")},
			{Tab: "全球节点", TabSub: "香港 · 日本 · 美国", Chip: "全球机房", Title: "一个账户\n开通全球机房", Sub: "香港、日本、美国和国内机房统一在一个控制台管理。", Points: []string{"4 个地区", "6 个机房", "统一账单"}, Price: "59", Cycle: "月", BtnLink: "/products.html", Image: Image("hero-globe", "")},
			{Tab: "双十二活动", TabSub: "全场低至 5 折", Chip: "限时活动", ChipHot: true, Title: "双十二云上狂欢\n全场低至 5 折", Sub: "云服务器首月 5 折，物理机直降 30%，新用户注册再领 100 元代金券。", Points: []string{"首月 5 折", "物理机 7 折", "100 元代金券"}, Price: "19.5", Cycle: "月", BtnLink: "/act/", Image: Image("hero-promo", "")},
		},
		Perks: []Perk{{Icon: "icons-promo-1", Title: "新人礼包", Desc: "注册领 100 元代金券", Link: "/act/"}, {Icon: "icons-promo-2", Title: "首单 5 折", Desc: "云服务器首月可用", Link: "/act/"},
			{Icon: "icons-promo-3", Title: "推广返佣", Desc: "推荐好友最高返 30%", Link: "/act/"}, {Icon: "icons-promo-5", Title: "企业认证", Desc: "认证后享企业专属价", Link: "/act/"}},
		Activity: &Activity{Title: "双十二云上狂欢", Desc: "云服务器首月 5 折、物理机直降 30%，新用户另送 100 元代金券。活动商品每人限购 1 台。", Tag: "限时活动", Link: "/act/", EndsAt: 4102416000000,
			Deals: []Deal{{Title: "香港 CN2 GIA", Tag: "首月 5 折", Desc: "2核2G · 40G SSD · 30M", Price: "19.5", Cycle: "月", Link: buy(1)}, {Title: "日本东京 BGP", Tag: "6 折", Desc: "2核4G · 50G SSD · 10M", Price: "35.4", Cycle: "月", Link: buy(2)},
				{Title: "美国独立服务器", Tag: "7 折", Desc: "E3-1230v3 · 16G · 500G SSD", Price: "279", Cycle: "月", Link: buy(6)}, {Title: "国内高防", Tag: "立减 300", Desc: "8核16G · 300G 防御 · 20M", Price: "999", Cycle: "月", Link: buy(7)}}},
		Categories: cats,
		Images:     demoImages("Debian|12 / 11", "Ubuntu|24.04 / 22.04", "Rocky Linux|9 / 8", "AlmaLinux|9", "CentOS Stream|9", "Windows Server|2022 / 2019", "宝塔面板|预装镜像", "Docker|预装镜像", "WordPress|预装镜像"),
		Solutions: []Solution{
			sol("ecommerce", "电商", "电商解决方案", "大促流量来得快，商城、订单和支付都不能掉线。按业务拆分前台、后台和数据库，峰值前临时加配置，活动后再降回来，只为高峰那几天付费。", "sol-ecommerce",
				Point{"峰值扛得住", "大促前在控制台升级配置，活动结束降配，只为高峰付费"}, Point{"订单数据安全", "数据库放独立服务器，每天自动快照，误操作可以回滚"}, Point{"跨境店铺不卡", "独立站放香港或美国，国内同事访问后台走 CN2 线路"}),
			sol("game", "游戏", "游戏开服解决方案", "我的世界、幻兽帕鲁和各类联机游戏，按玩家所在地区选机房；被攻击时由高防机房清洗流量，玩家不掉线，开新服几分钟就能上线。", "sol-game",
				Point{"延迟低", "按玩家地区选香港、国内 BGP 或日本机房"}, Point{"抗攻击", "高防机房单机 300G 防御，CC 攻击智能清洗"}, Point{"开服快", "控制台一键重装系统，几分钟换好环境"}),
			sol("website", "建站", "网站建设解决方案", "个人博客、企业官网、小程序后端，一台 2核2G 就够起步；香港机房免备案，开通当天就能上线，访问量上来了再升级配置。", "sol-website",
				Point{"起步成本低", "2核2G 每月几十元，按月付费，不用一次投入"}, Point{"免备案", "香港、日本、美国机房开通当天就能上线"}, Point{"环境现成", "宝塔面板、Docker 预装镜像可选，不用自己搭"}),
			sol("overseas", "出海", "跨境出海解决方案", "独立站和店铺后台放在海外，离买家近；国内同事访问走 CN2 线路也不卡。多个地区的机器在一个账户里管理，一张账单结清。", "sol-overseas",
				Point{"多地区可选", "香港、日本、新加坡、美国、德国机房"}, Point{"回国线路好", "CN2 GIA 线路，国内访问延迟低、晚高峰稳定"}, Point{"统一管理", "一个账户管理全部地区的服务器和账单"}),
			sol("security", "安全", "安全防护解决方案", "容易被攻击的业务放高防机房，攻击流量在机房入口就被清洗掉；再配合控制台的登录保护和操作记录，从网络到账号都有对应的手段。", "sol-security",
				Point{"抗 DDoS", "100G–300G 防御可选，攻击发生时实时告警"}, Point{"账号有保护", "两步验证、登录记录、异地登录提醒"}, Point{"数据可回滚", "快照和备份随时恢复到之前的状态"}),
			sol("enterprise", "企业", "企业上云解决方案", "企业官网、OA、ERP 这些内部系统迁到云上，不用再自己维护机房。对公转账、合同和发票都能在线办理，认证后有专人对接。", "sol-enterprise",
				Point{"对公付款", "支持对公转账和线下汇款，到账后自动入账"}, Point{"合同发票", "合同与发票在线申请，流程留痕"}, Point{"专人对接", "企业认证后分配专属客户经理"}),
		},
		Features: []Feature{{Title: "分钟级开通", Desc: "付款后系统自动创建实例，几分钟就能远程登录，不用等人工处理。", Tags: []string{"自动开通", "秒级扣费"}}, {Title: "配置随心调", Desc: "CPU、内存、硬盘、带宽按需选择，业务变大后在控制台直接升级。", Tags: []string{"弹性升级", "按月付费"}},
			{Title: "实时监控", Desc: "CPU、内存、带宽和硬盘用量一目了然，超出阈值自动提醒。", Tags: []string{"用量图表", "告警通知"}}, {Title: "7×24 小时支持", Desc: "工单、在线客服、电话全天有人值守，紧急问题优先处理。", Tags: []string{"工单", "在线客服"}},
			{Title: "快照与备份", Desc: "重装系统或升级前打个快照，出了问题一键回滚。", Tags: []string{"手动快照", "自动备份"}}, {Title: "账号安全", Desc: "两步验证、登录记录和异地登录提醒，守住你的账号和服务器。", Tags: []string{"两步验证", "登录记录"}}},
		Nodes: []Node{{Name: "香港 将军澳", Abbr: "HK", Line: "CN2 GIA", X: 47.6, Y: 46.5, Hub: true, PingURL: "https://hk.example.com/p.gif"}, {Name: "日本 东京", Abbr: "JP", Line: "BGP", X: 54.6, Y: 36.5, PingURL: "https://jp.example.com/p.gif"},
			{Name: "美国 洛杉矶", Abbr: "US", Line: "CN2 GIA", X: 77.5, Y: 38, PingURL: "https://us.example.com/p.gif"}, {Name: "江苏 宿迁", Abbr: "CN", Line: "BGP 多线", X: 49.2, Y: 36.5, LabelLeft: true, PingURL: "https://cn.example.com/p.gif"},
			{Name: "新加坡", Abbr: "SG", Line: "国际 BGP", X: 44.2, Y: 61, PingURL: "https://sg.example.com/p.gif"}, {Name: "德国 法兰克福", Abbr: "DE", Line: "国际 BGP", X: 15.5, Y: 23, PingURL: "https://de.example.com/p.gif"}},
		Stats: []Stat{{"12", "万+", "累计开通实例"}, {"3.6", "万", "服务客户"}, {"99.95", "%", "网络可用性"}, {"5", "分钟", "工单平均响应"}},
		Cases: []Testimonial{{"某游戏工作室", "运维负责人", "开服三年一直用这里的香港高防，被打过几次都没掉线，工单基本几分钟就有人回。", "高防服务器"},
			{"某跨境电商", "技术合伙人", "独立站放在美国 CN2，国内同事管后台也不卡。一个账户管三个地区的机器，账单也清楚。", "云服务器"}, {"某软件公司", "CTO", "测试环境按月开、用完就退，比自己买机器省事。", "云服务器"}},
		Certs:       []Cert{{Short: "经营许可证", Name: "增值电信业务经营许可证", Desc: "IDC / ISP 业务"}, {Short: "ICP 许可证", Name: "ICP 经营许可证", Desc: "互联网信息服务"}, {Short: "等保三级", Name: "等级保护三级备案", Desc: "信息系统安全"}, {Short: "ISO 27001", Name: "ISO 27001 认证", Desc: "信息安全管理体系"}},
		NewsFeature: &Article{Title: "洛杉矶机房扩容完成，新增 CN2 GIA 大带宽机型", Date: "2026-11-20", Category: "产品动态", URL: "/news/1.html"},
		NewsColumns: []NewsColumn{
			{Name: "网站公告", Articles: []Article{{Title: "香港机房部分 IP 段维护通知", Date: "11-22", URL: "/news/2.html"}, {Title: "关于实名认证升级的说明", Date: "11-18", URL: "/news/3.html"}, {Title: "工单系统升级完成", Date: "11-12", URL: "/news/4.html"}, {Title: "东京机房新增 IPv6 支持", Date: "10-26", URL: "/news/5.html"}, {Title: "支付通道恢复", Date: "10-15", URL: "/news/6.html"}, {Title: "国庆期间客服安排", Date: "09-28", URL: "/news/7.html"}}},
			{Name: "活动资讯", Articles: []Article{{Title: "双十二云上狂欢，全场低至 5 折", Date: "11-24", URL: "/news/8.html"}, {Title: "推荐好友返佣比例上调到 30%", Date: "11-10", URL: "/news/9.html"}, {Title: "企业认证用户专享折扣", Date: "10-30", URL: "/news/9.html"}, {Title: "年付 8 折长期有效", Date: "10-20", URL: "/news/9.html"}, {Title: "新用户 100 元代金券", Date: "10-08", URL: "/news/9.html"}, {Title: "中秋充值赠送活动", Date: "09-12", URL: "/news/9.html"}}}},
		HelpCards: []HelpCard{{Title: "帮助文档", Desc: "从开通、远程登录到建站的图文教程", Link: "/help/", LinkText: "查看文档"}, {Title: "提交工单", Desc: "技术问题交给工程师，平均 5 分钟响应", Link: "/console/support/tickets", LinkText: "去提交"}, {Title: "服务状态", Desc: "各机房网络与控制台的实时运行状态", Link: "/help/", LinkText: "查看状态"}},
		FAQs:      []FAQ{{"下单后多久能用？", "付款成功后系统自动创建，一般 1–5 分钟开通。"}, {"海外机房需要备案吗？", "不需要。"}, {"支持哪些付款方式？", "支付宝、微信支付和余额支付。"}, {"买错了可以退款或换配置吗？", "新购 3 天内可按服务条款申请退款。"}, {"服务器被攻击了怎么办？", "建议直接选高防服务器。"}},
	}
	return &Page{Shell: sh, Home: h}
}

func TestRenderHomeDemo(t *testing.T) {
	html, err := Render("home", demoPage())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	dump(t, "home-demo", html)
}

// demoImages 「名称|版本」→ 系统与应用条目，图标和颜色按名称取内置的，认不出的显示首字色块。
func demoImages(items ...string) (out []OSImage) {
	for _, it := range items {
		name, ver := it, ""
		for i := 0; i < len(it); i++ {
			if it[i] == '|' {
				name, ver = it[:i], it[i+1:]
				break
			}
		}
		icon, color := OSIcon(name)
		if color == "" {
			color = "#20a53a"
		}
		out = append(out, OSImage{Mark: string([]rune(name)[:1]), Name: name, Versions: ver, Color: color, Icon: icon})
	}
	return
}

func TestOSIcon(t *testing.T) {
	for name, file := range map[string]string{"Debian": "debian", "Windows Server 2022": "windows", "Rocky Linux": "rockylinux", "CentOS Stream": "centos", "openSUSE Leap": "opensuse", "RHEL 9": "redhat"} {
		url, color := OSIcon(name)
		if !HasAsset("img/os/"+file+".svg") || url == "" || color == "" {
			t.Errorf("%s 应匹配到内置图标 %s，得到 %q %q", name, file, url, color)
		}
	}
	if url, color := OSIcon("宝塔面板"); url != "" || color != "" {
		t.Errorf("认不出的名称不该有图标: %q %q", url, color)
	}
}
