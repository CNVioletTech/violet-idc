package storefront

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureShell() Shell {
	prods := []Product{
		{ID: 1, Name: "香港 CN2 GIA", Desc: "三网回国直连，免备案，几分钟开通", Category: "云服务器", Price: "39", Cycle: "月", Tag: "热销", URL: "/console/market/buy/1"},
		{ID: 2, Name: "日本东京", Desc: "BGP 国际线路，免备案", Category: "云服务器", Price: "59", Cycle: "月", URL: "/console/market/buy/2"},
		{ID: 3, Name: "定制方案", Desc: "按需定制", Category: "云服务器", URL: "/console/market/buy/3"},
	}
	return Shell{
		Site: Site{Name: "示例云", Brand: "#2F54EB", Phone: "400-000-0000", Email: "sales@example.com", Hours: "7×24 小时",
			ICP: "某ICP备00000000号", CatalogURL: "/console/market/catalog", BuyURL: "/console/market/buy/"},
		Nav: []NavItem{
			{Label: "产品与服务", Link: "/products.html", Mega: true},
			{Label: "解决方案", Link: "/#solutions", Groups: []NavGroup{{Title: "行业", Links: []Link{{Title: "电商", Desc: "大促不掉线", URL: "/solution/ecommerce.html"}}}}},
			{Label: "帮助", Link: "/help/", Badge: "NEW"},
		},
		Categories: []Category{{Key: "cloud", Name: "云服务器", Tagline: "按月付费，几分钟开通", Products: prods, MinPrice: "39"}, {Key: "metal", Name: "物理服务器", Products: prods[:1], MinPrice: "39"}},
		Hot:        prods[:2],
		Guarantees: []Guarantee{{Title: "7×24 小时服务", Desc: "工程师全天值守"}},
		Footer:     []FooterColumn{{Title: "产品", Links: []Link{{Title: "云服务器", URL: "/products.html?cat=cloud"}}}},
		Links:      []Link{{Title: "示例链接", URL: "https://example.com"}},
		CTA:        CTA{Title: "现在注册，几分钟开通第一台服务器", Sub: "云服务器，最低 ¥39/月起"},
	}
}

func fixtureHome() *Home {
	sh := fixtureShell()
	return &Home{
		Notice: &Link{Title: "双十二活动进行中", Desc: "立即查看", URL: "/act/"},
		Slides: []Slide{
			{Tab: "香港 CN2 GIA", TabSub: "回国三网直连", Chip: "新用户专享", ChipHot: true, Title: "香港 CN2 GIA\n云服务器", Sub: "三网回国直连，免备案。", Points: []string{"免备案", "几分钟开通"}, Price: "19.5", Cycle: "月", BtnLink: "/console/market/buy/1", Image: Image("", "hero-cloud")},
			{Tab: "高防", TabSub: "300G 防御", Title: "国内高防服务器", Sub: "BGP 多线。", BtnLink: "javascript:alert(1)", Image: Image("hero-shield", "hero-cloud")},
		},
		Perks:       []Perk{{Title: "新人礼包", Desc: "注册领代金券", Link: "/act/"}},
		Activity:    &Activity{Title: "双十二云上狂欢", Desc: "首月 5 折", Link: "/act/", Tag: "限时活动", EndsAt: 4102416000000, Deals: []Deal{{Title: "香港 CN2 GIA", Tag: "5 折", Desc: "2核2G", Price: "19.5", Cycle: "月", Link: "/console/market/buy/1"}, {Title: "企业上云", Note: "长期开放", Link: "/act/"}}},
		Categories:  sh.Categories,
		Images:      []OSImage{{Mark: "D", Name: "Debian", Versions: "12 / 11", Color: "#c70036"}},
		Solutions:   []Solution{{Key: "ecommerce", Name: "电商", Title: "电商解决方案", Desc: "大促流量来得快。", Points: []Point{{Title: "峰值扛得住", Desc: "大促前升级配置"}}, Products: sh.Hot}, {Key: "game", Name: "游戏", Title: "游戏开服解决方案"}},
		Features:    []Feature{{Title: "分钟级开通", Desc: "付款后自动创建", Tags: []string{"自动开通"}}},
		Nodes:       []Node{{Name: "香港 将军澳", Abbr: "HK", Line: "CN2 GIA", X: 47.6, Y: 46.5, Hub: true, PingURL: "https://hk.example.com/ping.gif"}, {Name: "日本 东京", Abbr: "JP", Line: "BGP", X: 54.6, Y: 36.5}},
		Stats:       []Stat{{Value: "12", Unit: "万+", Label: "累计开通实例"}, {Value: "99.95", Unit: "%", Label: "网络可用性"}},
		Cases:       []Testimonial{{Who: "某游戏工作室", Role: "运维负责人", Quote: "工单几分钟就有人回。", Product: "高防服务器"}},
		Certs:       []Cert{{Short: "经营许可证", Name: "增值电信业务经营许可证", Desc: "IDC / ISP"}},
		NewsFeature: &Article{ID: 1, Title: "洛杉矶机房扩容完成", Date: "2026-11-20", Category: "产品动态", URL: "/news/1.html"},
		NewsColumns: []NewsColumn{{Name: "网站公告", Articles: []Article{{Title: "维护通知", Date: "11-22", URL: "/news/2.html"}}}},
		HelpCards:   []HelpCard{{Title: "帮助文档", Desc: "图文教程", Link: "/help/", LinkText: "查看文档"}},
		FAQs:        []FAQ{{Q: "下单后多久能用？", A: "一般 1–5 分钟开通。"}},
	}
}

// dump 设了 SF_DUMP=目录 时把渲染结果写出去，方便用浏览器看、截图。
func dump(t *testing.T, name string, html []byte) {
	t.Helper()
	if dir := os.Getenv("SF_DUMP"); dir != "" {
		if err := DumpForPreview(dir, name, html); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenderHomeFull(t *testing.T) {
	p := &Page{Shell: fixtureShell(), Home: fixtureHome()}
	html, err := Render("home", p)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	s := string(html)
	dump(t, "home-full", html)
	for _, want := range []string{
		"<title>示例云</title>",
		":root,:host{--brand:#2f54eb}",
		"双十二活动进行中",
		`data-countdown="4102416000000"`,
		"香港 CN2 GIA<br>云服务器",
		`href="/console/market/buy/1"`,
		"价格面议",
		`data-ping="https://hk.example.com/ping.gif"`,
		`<path d="M47.60 46.50 Q`,
		"left:47.60%;top:46.50%",
		"某ICP备00000000号",
		`/_sf/css/site.css?v=`,
		"电商解决方案",
		"/solution/ecommerce.html",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("首页缺少 %q", want)
		}
	}
	if strings.Contains(s, "javascript:") {
		t.Error("危险链接没有被拦下")
	}
	if strings.Contains(s, "ZgotmplZ") {
		t.Error("有内容被模板引擎当作不安全值替换了")
	}
}

// 出厂状态：只有站名和商品。没配的栏目整块不能出现，更不能出现虚构内容。
func TestRenderHomeFactory(t *testing.T) {
	sh := fixtureShell()
	sh.Site = Site{Name: "紫薇 IDC 业务管理系统", CatalogURL: "/console/market/catalog", BuyURL: "/console/market/buy/"}
	sh.Guarantees, sh.Links, sh.Hot = nil, nil, nil
	sh.Nav = []NavItem{{Label: "产品与服务", Link: "/products.html", Mega: true}}
	h := &Home{
		Slides:     []Slide{{Title: "云服务器\n按月付费，几分钟开通", Price: "39", Cycle: "月", BtnLink: "/console/market/catalog", Image: Image("", "hero-cloud")}},
		Categories: sh.Categories[:1],
	}
	html, err := Render("home", &Page{Shell: sh, Home: h})
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	s := string(html)
	dump(t, "home-factory", html)
	for _, gone := range []string{
		`id="notice"`, `class="htabs"`, `class="perks"`, `id="deals"`, `id="solutions"`, "为什么选择",
		`id="infrastructure"`, `class="band"`, `id="cases"`, `id="certs"`, `id="news"`, `id="support"`,
		"友情链接", "服务热线", "--brand:", `class="ptabs"`,
	} {
		if strings.Contains(s, gone) {
			t.Errorf("出厂状态不该出现 %q", gone)
		}
	}
	for _, want := range []string{"买完之后，在控制台里全都自己来", "四步上云", "© 紫薇 IDC 业务管理系统", `<span class="mark">紫</span>`} {
		if !strings.Contains(s, want) {
			t.Errorf("出厂状态缺少 %q", want)
		}
	}
}

func TestSafeURL(t *testing.T) {
	cases := map[string]string{
		"":                       "#",
		"/act/":                  "/act/",
		"#solutions":             "#solutions",
		"news.html":              "/news.html",
		"https://example.com/a":  "https://example.com/a",
		"javascript:alert(1)":    "#",
		"//evil.example.com":     "#",
		"data:text/html,<script": "#",
		"tel:400-000-0000":       "tel:400-000-0000",
	}
	for in, want := range cases {
		if got := SafeURL(in); got != want {
			t.Errorf("SafeURL(%q) = %q，应为 %q", in, got, want)
		}
	}
}

func TestImage(t *testing.T) {
	if got := Image("/uploads/a.png", "hero-cloud"); got != "/uploads/a.png" {
		t.Errorf("上传的图片地址应原样使用，得到 %q", got)
	}
	if got := Image("hero-shield", "hero-cloud"); !strings.HasPrefix(got, "/_sf/img/hero-shield.webp?v=") {
		t.Errorf("内置图名应取内置资源，得到 %q", got)
	}
	if got := Image("不存在的名字", "hero-cloud"); !strings.HasPrefix(got, "/_sf/img/hero-cloud.webp?v=") {
		t.Errorf("认不出的名字应退回默认图，得到 %q", got)
	}
	if got := Image("//evil.example.com/x.png", ""); got != "" {
		t.Errorf("协议相对地址不该被当成图片地址，得到 %q", got)
	}
}

// 页头页脚单独渲染（给控制台访客选购页用）：只有这两块，不带整页外壳。
func TestRenderShell(t *testing.T) {
	p := &Page{Shell: fixtureShell()}
	header, footer, err := RenderShell(p)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(header), "<header") || !strings.Contains(header, "产品与服务") || !strings.Contains(header, `class="mega"`) {
		t.Errorf("页头不对: %.80s", header)
	}
	if !strings.HasPrefix(strings.TrimSpace(footer), "<footer") || !strings.Contains(footer, "某ICP备00000000号") {
		t.Errorf("页脚不对: %.80s", footer)
	}
	if strings.Contains(header+footer, "<html") || strings.Contains(header+footer, "<script") {
		t.Error("页头页脚里不该有整页外壳或脚本")
	}
	if BrandCSS("#2F54EB") != ":root,:host{--brand:#2f54eb}" || BrandCSS("red;}body{display:none") != "" {
		t.Error("品牌主色样式只认 #rrggbb")
	}
}

// 页头登录态的约定（site.js 判断、site.css 显隐、控制台嵌页头时也照这个约定打类）：
// 登录 / 注册带 data-auth，只给访客看；「进入控制台」带 data-authed，只给已登录客户看；
// 「控制台」入口两种状态都在。电脑端页头和手机菜单都要标上，漏一个就是已登录还顶着「登录」。
func TestShellHeaderAuthMarkers(t *testing.T) {
	header, _, err := RenderShell(&Page{Shell: fixtureShell()})
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	for _, href := range []string{"/console/login", "/console/register"} {
		n := strings.Count(header, `href="`+href+`"`)
		marked := strings.Count(header, `href="`+href+`" data-auth="`)
		if n != 2 || marked != n {
			t.Errorf("%s 应在电脑端页头和手机菜单各出现一次且都带 data-auth：共 %d 处，带标记 %d 处", href, n, marked)
		}
	}
	if !strings.Contains(header, `data-auth="login">登录</a>`) || !strings.Contains(header, `data-auth="register">免费注册</a>`) {
		t.Error("data-auth 的取值（login / register）是和控制台共用的约定，不能改")
	}
	if !strings.Contains(header, `href="/console/" data-authed>进入控制台</a>`) {
		t.Error("手机菜单缺少只给已登录客户看的「进入控制台」")
	}
	if !strings.Contains(header, `class="hide-m to-console" href="/console/">控制台</a>`) || !strings.Contains(header, `<a class="l" href="/console/">控制台</a>`) {
		t.Error("「控制台」入口不分登录态，不能带 data-auth")
	}

	css, err := embedded.ReadFile("assets/css/site.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"html.sf-authed [data-auth],:host(.sf-authed) [data-auth],",
		"html:not(.sf-authed) [data-authed],:host(:not(.sf-authed)) [data-authed]{display:none!important}",
	} {
		if !strings.Contains(string(css), want) {
			t.Errorf("site.css 缺少登录态显隐规则 %q", want)
		}
	}
}

// 已登录客户的预判脚本必须内联在 <head> 里、样式表之前：放进 defer 的 site.js 就来不及了，「登录」照样一闪。
// 且必须自带兜底计时器，接口慢或 site.js 没加载时不能让登录 / 注册一直藏着。
func TestLayoutAuthHint(t *testing.T) {
	html, err := Render("home", &Page{Shell: fixtureShell(), Home: fixtureHome()})
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	s := string(html)
	hint := strings.Index(s, `localStorage.getItem('sf-authed')`)
	css := strings.Index(s, `<link rel="stylesheet"`)
	body := strings.Index(s, "<body")
	if hint < 0 || css < 0 || hint > css || hint > body {
		t.Fatalf("登录态预判脚本应在 <head> 的样式表之前：hint=%d css=%d body=%d", hint, css, body)
	}
	if !strings.Contains(s, `if(!d.hasAttribute('data-auth-state'))d.classList.remove('sf-authed')`) {
		t.Error("预判脚本缺少兜底计时器")
	}
}

// 官网脚本的请求必须统一走 site.js 里的 api()：它负责带 X-Requested-With。
// 服务端 CookieCSRFGuard 对带着登录 Cookie 的写请求要求这个头，漏了就是 403 + 10022 ——
// 活动页领券、关于我们留言就这样对已登录客户坏过。这里卡住"另写一个裸 fetch / XHR"的口子。
func TestSiteScriptRequestsGoThroughAPI(t *testing.T) {
	const helper = "function api(url, opt) {"
	total := 0
	err := fs.WalkDir(embedded, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		b, err := embedded.ReadFile(p)
		if err != nil {
			return err
		}
		s := string(b)
		total += strings.Count(s, "fetch(")
		for _, bad := range []string{"new XMLHttpRequest", "sendBeacon(", "$.ajax", "$.post("} {
			if strings.Contains(s, bad) {
				t.Errorf("%s 里有 %s：官网请求要走 site.js 的 api()", p, bad)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	js, err := embedded.ReadFile("assets/js/site.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	i := strings.Index(s, helper)
	if i < 0 {
		t.Fatal("site.js 里找不到统一请求封装 api()")
	}
	body := s[i:]
	if end := strings.Index(body, "\n  }\n"); end > 0 {
		body = body[:end]
	}
	if total != 1 || !strings.Contains(body, "return fetch(url, init)") {
		t.Errorf("官网脚本里 fetch( 出现 %d 次，应当只在 api() 里出现一次", total)
	}
	if !strings.Contains(body, `'X-Requested-With': 'XMLHttpRequest'`) || !strings.Contains(body, `credentials: 'same-origin'`) {
		t.Error("api() 必须带 X-Requested-With 并同源带 Cookie")
	}
}

// 官网"要先登录"的跳转与控制台的约定：/console/login?back=<pathname+search>，只编码一次，
// 全部走 site.js 的 toLogin()。旧的 from 参数控制台不认、还编了两次码，客户登录后回不到活动页。
func TestLoginRedirectUsesBack(t *testing.T) {
	js, err := embedded.ReadFile("assets/js/site.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	if want := `location.href = '/console/login?back=' + encodeURIComponent(location.pathname + location.search);`; !strings.Contains(s, want) {
		t.Errorf("toLogin() 应跳 %s", want)
	}
	// 只数字符串字面量（注释里写约定时也会提到这个地址）
	if n := strings.Count(s, "'/console/login") + strings.Count(s, `"/console/login`); n != 1 {
		t.Errorf("site.js 里拼了 %d 处 /console/login：要先登录的跳转都应走 toLogin()", n)
	}
	for _, bad := range []string{"from=", "encodeURIComponent(encodeURIComponent"} {
		if strings.Contains(s, bad) {
			t.Errorf("site.js 里不该再有 %q", bad)
		}
	}
	tpls, err := fs.Glob(embedded, "tpl/*.gohtml")
	if err != nil || len(tpls) == 0 {
		t.Fatalf("找不到模板: %v", err)
	}
	for _, name := range tpls {
		b, err := embedded.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "from=") {
			t.Errorf("%s 里不该有 from= 跳转参数", name)
		}
	}
}

// 在 node 里把 site.js 整个跑一遍，核对未登录领券的跳转：back 解码一次正好还原 pathname+search（场景见
// testdata/site_login_sim.js）。没装 node 就跳过，上面的字符串断言照样守着。
func TestLoginRedirectInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("skip: 没有 node")
	}
	js, err := embedded.ReadFile("assets/js/site.js")
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "site.js")
	if err := os.WriteFile(f, js, 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd := exec.Command(node, filepath.Join("testdata", "site_login_sim.js"), f)
	cmd.Stderr = &stderr // 本机 node 可能往 stderr 打无关警告，只看 stdout
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("node 模拟失败: %v\n%s\n%s", err, out, stderr.String())
	}
}

// 已登录客户看不到任何注册入口：模板里每个指向 /console/register 的链接都要带 data-auth="register"
// （页头、手机菜单、页脚上方 CTA、首页「控制台」介绍区），CTA 和首页介绍区要有只给已登录客户看的
// 「进入控制台」顶上，免得按钮区空出来；后台内容里运营填的注册链接带不上标记，样式表按地址兜底。
func TestRegisterEntriesHiddenWhenAuthed(t *testing.T) {
	html, err := Render("home", &Page{Shell: fixtureShell(), Home: fixtureHome()})
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	s := string(html)
	n := strings.Count(s, `href="/console/register"`)
	marked := strings.Count(s, `href="/console/register" data-auth="register"`)
	if n < 4 || marked != n {
		t.Errorf("首页指向注册页的链接 %d 个，带 data-auth=\"register\" 的 %d 个：应当全部带上（至少页头、手机菜单、CTA、控制台介绍区 4 处）", n, marked)
	}
	cta := s[strings.Index(s, `<section class="cta">`):]
	cta = cta[:strings.Index(cta, `</section>`)]
	if !strings.Contains(cta, `href="/console/" data-authed>进入控制台</a>`) {
		t.Error("CTA 缺少只给已登录客户看的「进入控制台」")
	}
	con := s[strings.Index(s, `<div class="console"`):]
	con = con[:strings.Index(con, `<div class="steps">`)]
	if !strings.Contains(con, `data-auth="register">免费注册体验</a>`) || !strings.Contains(con, `href="/console/" data-authed>进入控制台</a>`) {
		t.Error("首页控制台介绍区：「免费注册体验」要带 data-auth，并有「进入控制台」顶上")
	}
	css, err := embedded.ReadFile("assets/css/site.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), `html.sf-authed a[href="/console/register"],html.sf-authed a[href^="/console/register?"],`) {
		t.Error("site.css 缺少按地址兜底隐藏注册链接的规则")
	}
}

// 页脚上方 CTA 的标题按登录态换：访客看「现在注册……」（data-auth），已登录客户看 AuthedTitle（data-authed），
// 由 site.css 按 sf-authed 显隐。没配 AuthedTitle 时只出一个不带标记的标题，谁都看得到（行为和以前一样）。
func TestCTATitleByAuthState(t *testing.T) {
	p := &Page{Shell: fixtureShell(), Home: fixtureHome()}
	p.CTA.AuthedTitle = "欢迎回来，进入控制台管理你的服务"
	html, err := Render("home", p)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	s := string(html)
	if !strings.Contains(s, `<h2 data-auth="cta">`+p.CTA.Title+`</h2><h2 data-authed>欢迎回来，进入控制台管理你的服务</h2>`) {
		t.Error("CTA 标题应当是：访客标题带 data-auth，紧跟只给已登录客户看的 data-authed 标题")
	}

	p.CTA.AuthedTitle = ""
	html, err = Render("home", p)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if s := string(html); !strings.Contains(s, `<h2>`+p.CTA.Title+`</h2>`) || strings.Contains(s, `data-auth="cta"`) {
		t.Error("没配 AuthedTitle 时 CTA 标题不该带登录态标记")
	}
}
