package sitecms

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/storefront"
)

func TestSfSite_ShopEntry(t *testing.T) {
	s := sfSite(map[string]string{"site.name": " 示例云 ", "site.brand_color": "#2f54eb"})
	if s.Name != "示例云" || s.CatalogURL != "/console/market/catalog" || s.BuyURL != "/console/market/buy/" {
		t.Fatalf("默认选购入口不对: %+v", s)
	}
	s = sfSite(map[string]string{"shop.entry_template": "true"})
	if s.CatalogURL != "/shop" || s.BuyURL != "/shop?id=" {
		t.Fatalf("开了商店模板入口后应走 /shop: %+v", s)
	}
	if s.Name != "紫薇 IDC 业务管理系统" {
		t.Fatalf("没配站名时应有兜底，得到 %q", s.Name)
	}
}

func TestSfLegalLinks(t *testing.T) {
	got := sfLegalLinks(`[{"name":"隐私政策","url":"/privacy.html"},{"name":"","url":"/x"}]`)
	if len(got) != 1 || got[0].Title != "隐私政策" || got[0].URL != "/privacy.html" {
		t.Fatalf("页脚链接解析不对: %+v", got)
	}
	if sfLegalLinks("") != nil || sfLegalLinks("{写坏了") != nil {
		t.Fatal("空值或写坏的 JSON 应当没配")
	}
}

func TestMinPriceAndFirstLine(t *testing.T) {
	p, c := minPrice([]storefront.Product{{Price: "59", Cycle: "月"}, {Price: ""}, {Price: "30.45", Cycle: "年"}, {Price: "0"}})
	if p != "30.45" || c != "年" {
		t.Fatalf("最低起价应为 30.45/年，得到 %s/%s", p, c)
	}
	if p, _ := minPrice(nil); p != "" {
		t.Fatalf("没有商品时不该有起价，得到 %q", p)
	}
	if got := firstLine("  第一行。\n第二行"); got != "第一行。" {
		t.Fatalf("只取第一行，得到 %q", got)
	}
	if got := []rune(firstLine(strings.Repeat("长", 80))); len(got) != 59 || got[58] != '…' {
		t.Fatalf("超长简介应截断到 58 字加省略号，得到 %d 字", len(got))
	}
}

func TestSfCategories_SkipEmptyAndHotFallback(t *testing.T) {
	site := sfSite(nil)
	hp := &homeProducts{
		Categories: []homeProductCategory{
			{Key: "cloud", Name: "云服务器", Products: []homeProductItem{{Id: 7, Name: "A", Price: "39", Cycle: "月"}, {Id: 8, Name: "B", Price: "19"}}},
			{Key: "empty", Name: "空分类"},
		},
		Featured: []homeProductItem{{Id: 7, Name: "A"}},
	}
	cats, hot := sfCategories(site, hp)
	if len(cats) != 1 || cats[0].Key != "cloud" || cats[0].MinPrice != "19" {
		t.Fatalf("空分类应跳过、起价取最低: %+v", cats)
	}
	if cats[0].Products[0].URL != "/console/market/buy/7" {
		t.Fatalf("商品选购地址不对: %q", cats[0].Products[0].URL)
	}
	if len(hot) != 1 || hot[0].ID != 7 {
		t.Fatalf("没配热门时应退回核心产品: %+v", hot)
	}
	if c, h := sfCategories(site, nil); c != nil || h != nil {
		t.Fatal("取不到商品时应全空")
	}
}

func TestSfNews(t *testing.T) {
	if f, cols := sfNews(nil); f != nil || cols != nil {
		t.Fatal("没有文章时新闻区应整块不显示")
	}
	arts := []storefront.Article{
		{ID: 1, Title: "头条", Category: "产品动态", Date: "2026-11-20"},
		{ID: 2, Title: "公告一", Category: "网站公告", Date: "2026-11-18"},
		{ID: 3, Title: "活动一", Category: "活动资讯", Date: "2026-11-10"},
		{ID: 4, Title: "第三个分类", Category: "行业新闻", Date: "2026-11-01"},
		{ID: 5, Title: "公告二", Category: "网站公告", Date: "2026-10-30"},
	}
	f, cols := sfNews(arts)
	if f == nil || f.ID != 1 || f.Date != "2026-11-20" {
		t.Fatalf("最新一篇做大图且保留完整日期: %+v", f)
	}
	if len(cols) != 2 || cols[0].Name != "网站公告" || len(cols[0].Articles) != 2 || cols[1].Name != "活动资讯" {
		t.Fatalf("其余按分类分成最多两栏: %+v", cols)
	}
	if cols[0].Articles[0].Date != "11-18" {
		t.Fatalf("列表里日期只放月-日，得到 %q", cols[0].Articles[0].Date)
	}
}

func TestParseEndsAt(t *testing.T) {
	future := time.Now().Add(48 * time.Hour).In(time.FixedZone("CST", 8*3600))
	if got := parseEndsAt(future.Format("2006-01-02 15:04")); got <= time.Now().UnixMilli() {
		t.Fatalf("未来时间应返回毫秒时间戳，得到 %d", got)
	}
	for _, s := range []string{"", "2020-01-01", "不是时间"} {
		if got := parseEndsAt(s); got != 0 {
			t.Errorf("parseEndsAt(%q) 应为 0（不显示倒计时），得到 %d", s, got)
		}
	}
}

func TestIsVideo(t *testing.T) {
	if !isVideo("/assets/video/hero-1.MP4?v=1") || isVideo("/uploads/a.webp") || isVideo("") {
		t.Fatal("视频地址判断不对")
	}
}

// 真库测试：用当前库里的装修数据把首页渲染出来。数据库不可用时跳过。
// 设了 SF_DUMP=目录 会把 HTML 和静态资源写出去，方便用浏览器看、截图。
func TestStorefrontHome_Live(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	invalidateStorefront()
	snap := storefrontSnapshot(context.Background())
	if snap == nil || snap.home == nil {
		t.Fatal("取不到全站数据")
	}
	if len(snap.home.Slides) == 0 {
		t.Fatal("首屏至少要有一屏（没配轮播时用商品或站名自动生成）")
	}
	page := &storefront.Page{Shell: snap.shell, Home: snap.home}
	html, err := storefront.Render("home", page)
	if err != nil {
		t.Fatalf("首页渲染失败: %v", err)
	}
	s := string(html)
	if strings.Contains(s, "ZgotmplZ") {
		t.Error("有内容被模板引擎当作不安全值替换了")
	}
	if !strings.Contains(s, snap.shell.Site.Name) {
		t.Error("页面里没有站点名")
	}
	if dir := os.Getenv("SF_DUMP"); dir != "" {
		if err := storefront.DumpForPreview(dir, "home-live", html); err != nil {
			t.Fatal(err)
		}
		t.Logf("已写出 %s", filepath.Join(dir, "home-live.html"))
	}
	// 第二次取应命中缓存（同一个对象）
	if again := storefrontSnapshot(context.Background()); again != snap {
		t.Error("一分钟内第二次取应命中缓存")
	}
}

func TestSpecLinesAndTagline(t *testing.T) {
	got := specLines("三网回国直连，免备案\nCPU：2 核\n内存: 2 GB\n这一行不是规格\n硬盘|40G SSD\n带宽：30 Mbps\n第五项：不要")
	want := []string{"CPU|2 核", "内存|2 GB", "硬盘|40G SSD", "带宽|30 Mbps"}
	if len(got) != 4 {
		t.Fatalf("应取 4 项规格，得到 %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 项应为 %q，得到 %q", i+1, want[i], got[i])
		}
	}
	if specLines("只有一句简介") != nil {
		t.Error("只有一句简介时没有规格")
	}
	// 第一行本身就是「名称：值」：不当介绍、当规格（老财务的简介没有介绍句，全是规格行）
	if got := specLines("CPU：2 核"); len(got) != 1 || got[0] != "CPU|2 核" || firstLine("CPU：2 核") != "" {
		t.Errorf("第一行是规格行时应当规格、没有介绍: %v %q", got, firstLine("CPU：2 核"))
	}
	tag, pts := splitTagline("按月付费，几分钟开通\n分钟级开通\n\n自助重装\n支持快照\n多出来的")
	if tag != "按月付费，几分钟开通" || len(pts) != 3 || pts[1] != "自助重装" {
		t.Errorf("标语拆分不对: %q %v", tag, pts)
	}
}

func TestSplitDescribeAndBuyLink(t *testing.T) {
	sub, pts := splitDescribe("三网回国直连。\n免备案\n\n几分钟开通\n3\n4\n5")
	if sub != "三网回国直连。" || len(pts) != 4 || pts[0] != "免备案" {
		t.Errorf("描述拆分不对: %q %v", sub, pts)
	}
	for in, want := range map[string]string{
		"/console/market/buy/12": "12", "/shop?id=7": "7", "/console/market/buy/3?from=home": "3",
		"/console/market/catalog": "", "https://example.com/console/market/buy/1": "", "/products.html": "",
	} {
		got := ""
		if m := reBuyLink.FindStringSubmatch(in); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("reBuyLink(%q) = %q，应为 %q", in, got, want)
		}
	}
}

// 上游同步、魔方迁移来的简介是 HTML：先转成纯文本行再拆，卡片上不露尖括号，规格格子拆得出来。
func TestSfProductHTMLDesc(t *testing.T) {
	site := storefront.Site{BuyURL: "/shop?id="}
	cases := []struct {
		name, desc, intro string
		specs             []string
		region            string
	}{
		{"老财务每行一个 li", "<li><strong>核心：</strong>2H</li><li><strong>内存：</strong>4G</li><li><strong>带宽：</strong>500M</li>",
			"", []string{"核心|2H", "内存|4G", "带宽|500M"}, ""},
		{"老财务 ul 包一整段", "<ul><li>地区：美国</li><li>CPU：2核</li><li>内存：4G</li></ul>", "", []string{"CPU|2核", "内存|4G"}, "美国"},
		{"魔方迁移 h6 / br", "<h6>湖北十堰电信<br>\n CPU：2核心E5-2699 v4<br>\n 内存：2G DDR4<br>\n 硬盘：30+50GB<br></h6>",
			"湖北十堰电信", []string{"CPU|2核心E5-2699 v4", "内存|2G DDR4", "硬盘|30+50GB"}, ""},
		{"实体", "<p>R&amp;D&nbsp;专线</p><p>带宽：100&nbsp;M</p>", "R&D 专线", []string{"带宽|100 M"}, ""},
		{"脚本与事件属性", `<p>介绍<script>alert(1)</script></p><img src=x onerror="alert(2)"><li>内存：4G</li>`, "介绍", []string{"内存|4G"}, ""},
		{"一句话 + 名称：值", "三网回国直连\nCPU：2 核\n内存: 2 GB", "三网回国直连", []string{"CPU|2 核", "内存|2 GB"}, ""},
	}
	for _, c := range cases {
		p := sfProduct(site, homeProductItem{Id: 7, Name: "x", Desc: c.desc})
		if p.Desc != c.intro || p.Region != c.region || strings.Join(p.Specs, ",") != strings.Join(c.specs, ",") {
			t.Errorf("%s: intro=%q region=%q specs=%v", c.name, p.Desc, p.Region, p.Specs)
		}
		for _, v := range append([]string{p.Desc, p.Region}, p.Specs...) {
			if strings.ContainsAny(v, "<>") {
				t.Errorf("%s: 还有尖括号: %q", c.name, v)
			}
		}
	}
}
