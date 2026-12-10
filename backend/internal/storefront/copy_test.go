package storefront

import (
	"strings"
	"testing"
)

// 官网固定文字（后台「首页装修 → 官网固定文案」，home_copy）：没配时一个字都不能变，
// 配了能关掉控制台能力区、上云步骤区，能换掉「系统自动开通」这些说法。

func render(t *testing.T, page string, p *Page) string {
	t.Helper()
	html, err := Render(page, p)
	if err != nil {
		t.Fatalf("渲染 %s 失败: %v", page, err)
	}
	return string(html)
}

func productsPage(sh Shell) *Page {
	cats := sh.Categories
	return &Page{Shell: sh, Products: &ProductsPage{Categories: cats, Products: cats[0].Products, Total: len(cats[0].Products)}}
}

func TestCopyFactoryUnchanged(t *testing.T) {
	sh := fixtureShell() // Copy 是零值 = 出厂
	home := render(t, "home", &Page{Shell: sh, Home: fixtureHome()})
	for _, want := range []string{
		"<p>云服务器、物理服务器，下单后系统自动开通</p>",
		`<div class="console">`, "买完之后，在控制台里全都自己来", "不用发工单等人处理，常用操作在控制台点一下就完成。",
		"开机、关机、重启", "网页远程控制台", "余额与账单",
		`<div class="steps">`, "<h2>四步上云</h2>", "不用联系销售，也不用等人工，全程自己在线完成",
		"<b>注册账号</b><span>手机号或邮箱注册，几十秒完成</span>",
		"<b>自动开通</b><span>系统自动开通，在控制台里管理</span>",
		"img/icons-feature-6.webp", "img/icons-promo-3.webp", "<em>4</em>",
	} {
		if !strings.Contains(home, want) {
			t.Errorf("出厂首页缺少 %q", want)
		}
	}
	if n := strings.Count(home, `<div class="step">`); n != 4 {
		t.Errorf("出厂应有 4 个步骤，实际 %d", n)
	}

	list := render(t, "products", productsPage(sh))
	if !strings.Contains(list, "共 3 款在售，在线下单，系统自动开通。") {
		t.Error("出厂产品列表页头的一句变了")
	}

	about := render(t, "about", &Page{Shell: sh, About: &AboutPage{}})
	if !strings.Contains(about, `placeholder="`+DefaultLeadPlaceholder+`"`) {
		t.Error("关于我们留言框应是中性的出厂占位")
	}
	if strings.Contains(about, "10 台香港云服务器") {
		t.Error("关于我们留言框不该再写死具体产品（香港云服务器）")
	}
}

func TestCopyConfigured(t *testing.T) {
	sh := fixtureShell()
	sh.Copy = Copy{
		ProductsSub:     "服务器托管、增值业务，下单后专人对接",
		ProductsHero:    "共 {n} 款在售，下单后工作人员与你联系",
		ConsoleHidden:   true,
		StepsTitle:      "四步上架",
		Steps:           [4]Point{3: {Title: "人工开通", Desc: "工作人员开通后短信通知你"}},
		LeadPlaceholder: "比如：需要托管几台服务器、几 U、带宽多少",
	}
	home := render(t, "home", &Page{Shell: sh, Home: fixtureHome()})
	for _, want := range []string{
		"<p>服务器托管、增值业务，下单后专人对接</p>",
		"<h2>四步上架</h2>",
		"<b>注册账号</b>", // 没改的步骤用出厂文字
		"<b>人工开通</b><span>工作人员开通后短信通知你</span>",
		"为什么选择示例云", // 特性卡照旧
	} {
		if !strings.Contains(home, want) {
			t.Errorf("首页缺少 %q", want)
		}
	}
	for _, gone := range []string{`class="console"`, "买完之后", "下单后系统自动开通", "<b>自动开通</b>"} {
		if strings.Contains(home, gone) {
			t.Errorf("配置后首页不该再出现 %q", gone)
		}
	}

	list := render(t, "products", productsPage(sh))
	if !strings.Contains(list, "共 3 款在售，下单后工作人员与你联系") || strings.Contains(list, "系统自动开通") {
		t.Error("产品列表页头没按配置换掉（{n} 要换成在售数）")
	}
	about := render(t, "about", &Page{Shell: sh, About: &AboutPage{}})
	if !strings.Contains(about, `placeholder="比如：需要托管几台服务器、几 U、带宽多少"`) {
		t.Error("留言框占位没按配置显示")
	}
}

// 两块都关、又没配特性卡：整个 #why 区块不输出，不能留下一个空白段落。
func TestCopyAllHiddenDropsSection(t *testing.T) {
	sh := fixtureShell()
	sh.Copy = Copy{ConsoleHidden: true, StepsHidden: true}
	h := fixtureHome()
	h.Features = nil
	home := render(t, "home", &Page{Shell: sh, Home: h})
	for _, gone := range []string{`id="why"`, `class="console"`, `class="steps"`, "四步上云"} {
		if strings.Contains(home, gone) {
			t.Errorf("都关掉后不该出现 %q", gone)
		}
	}
	// 只关控制台：步骤区顶到区块开头，不留控制台那块的上边距
	sh.Copy = Copy{ConsoleHidden: true}
	home = render(t, "home", &Page{Shell: sh, Home: h})
	if !strings.Contains(home, `<div class="steps" style="margin-top:0">`) {
		t.Error("只剩步骤区时应去掉它的上边距")
	}
}

func TestCopyConsolePoints(t *testing.T) {
	c := Copy{ConsolePoints: []string{"远程开关机", "带外管理"}}
	if got := c.ConsoleItems(); len(got) != 2 || got[1] != "带外管理" {
		t.Errorf("要点应按配置：%v", got)
	}
	if got := (Copy{}).ConsoleItems(); len(got) != 8 {
		t.Errorf("出厂要点应是 8 条：%v", got)
	}
	if got := (Copy{}).ProductsSubText(nil); got != "，下单后系统自动开通" {
		t.Errorf("没有分类时的副标题和以前的模板一致：%q", got)
	}
}
