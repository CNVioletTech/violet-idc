package sitecms

import (
	"context"
	"os"
	"strings"
	"testing"

	"Printf/backend_template/biz/service/coupon_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/storefront"

	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

func TestBuildProductsPage(t *testing.T) {
	cats := []storefront.Category{
		{Key: "cloud", Name: "云服务器", Products: []storefront.Product{{ID: 1, Price: "59"}, {ID: 2, Price: ""}, {ID: 3, Price: "39"}}},
		{Key: "metal", Name: "物理服务器", Products: []storefront.Product{{ID: 4, Price: "899"}}},
	}
	all := buildProductsPage(cats, "", "", "")
	if all.Cur != nil || all.Total != 4 || len(all.Products) != 4 || all.Sort != "" {
		t.Fatalf("不带参数应列出全部: %+v", all)
	}
	one := buildProductsPage(cats, "metal", "", "乱填")
	if one.Cur == nil || one.Cur.Key != "metal" || len(one.Products) != 1 || one.Sort != "" {
		t.Fatalf("按分类筛选不对: %+v", one)
	}
	if got := buildProductsPage(cats, "不存在", "", ""); got.Cur != nil || len(got.Products) != 4 {
		t.Fatal("不存在的分类应当作「全部」")
	}
	ids := func(pp *storefront.ProductsPage) (s string) {
		for _, p := range pp.Products {
			s += string(rune('0' + p.ID))
		}
		return
	}
	if got := ids(buildProductsPage(cats, "", "", "asc")); got != "3142" {
		t.Errorf("价格从低到高、面议排最后，应为 3142，得到 %s", got)
	}
	if got := ids(buildProductsPage(cats, "", "", "desc")); got != "4132" {
		t.Errorf("价格从高到低、面议排最后，应为 4132，得到 %s", got)
	}
	// 排序不能改动分类里商品原来的顺序（快照是所有请求共用的）
	if cats[0].Products[0].ID != 1 {
		t.Error("排序把共用的分类数据改了")
	}
}

func TestGroupKBAndPageList(t *testing.T) {
	var arts []storefront.Article
	for i := 0; i < 8; i++ {
		arts = append(arts, storefront.Article{ID: int64(i), Category: "新手入门"})
	}
	arts = append(arts, storefront.Article{ID: 9})
	g := groupKB(arts)
	if len(g) != 2 || g[0].Count != 8 || len(g[0].Articles) != 6 || g[1].Name != "其它" {
		t.Fatalf("分组不对: %+v", g)
	}
	if got := pageList(1, 3); len(got) != 3 || got[0] != 1 {
		t.Errorf("页码条不对: %v", got)
	}
	if got := pageList(5, 9); len(got) != 5 || got[0] != 3 || got[4] != 7 {
		t.Errorf("页码条应是当前页前后各两页: %v", got)
	}
	if pageList(1, 0) != nil {
		t.Error("没有内容时不该有页码")
	}
}

func TestIsLegacyActLink(t *testing.T) {
	for _, u := range []string{"/act/new-journey.html", "/act/detail.html?key=x", "/act/index.html#offers", "/#news"} {
		if !isLegacyActLink(u) {
			t.Errorf("%s 是旧官网的活动地址", u)
		}
	}
	for _, u := range []string{"/act/", "/products.html", "https://example.com/a"} {
		if isLegacyActLink(u) {
			t.Errorf("%s 不是旧地址", u)
		}
	}
}

// 真库测试：把全部页面地址走一遍路由——状态码、跳转目标、没有被模板引擎拦掉的内容。
// 数据库不可用时跳过。设了 SF_DUMP=目录 会把每个页面写出去，方便用浏览器看、截图。
func TestStorefrontRoutes_Live(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	// 放一个临时的解决方案，保证详情页和「标识不存在就跳走」两条路径都测到
	bg := context.Background()
	if _, err := globals.DB.Pool.Exec(bg, `INSERT INTO site_solutions (solution_key, name, title, description, points, sort, status, created_at, updated_at)
		VALUES ('sf-route-test', '路由测试方案', '路由测试方案标题', '只在测试里存在', '["要点一"]'::jsonb, 999, 1, NOW(), NOW())
		ON CONFLICT (solution_key) DO NOTHING`); err != nil {
		t.Skipf("seed solution: %v", err)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(bg, `DELETE FROM site_solutions WHERE solution_key = 'sf-route-test'`)
		invalidateStorefront()
	}()
	invalidateStorefront()
	eng := route.NewEngine(config.NewOptions(nil))
	RegisterStorefrontRoutes(eng)
	snap := storefrontSnapshot(context.Background())
	dir := os.Getenv("SF_DUMP")

	get := func(method, url string) *ut.ResponseRecorder {
		return ut.PerformRequest(eng, method, url, nil)
	}
	okPage := func(name, url string) {
		t.Helper()
		w := get("GET", url)
		body := string(w.Body.Bytes())
		if w.Code != 200 {
			t.Errorf("%s 应返回 200，得到 %d", url, w.Code)
			return
		}
		if strings.Contains(body, "ZgotmplZ") {
			t.Errorf("%s 有内容被模板引擎当作不安全值替换了", url)
		}
		if !strings.Contains(body, "</html>") || !strings.Contains(body, snap.shell.Site.Name) {
			t.Errorf("%s 页面不完整", url)
		}
		if strings.Contains(body, "<script>alert") {
			t.Errorf("%s 把正文里的脚本原样输出了", url)
		}
		if ct := string(w.Header().Peek("Content-Type")); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s 的 Content-Type 是 %q", url, ct)
		}
		if dir != "" {
			// 预览文件里的站内链接改成相对的文件名，方便本地点着看
			if err := storefront.DumpForPreview(dir, name, w.Body.Bytes()); err != nil {
				t.Fatal(err)
			}
		}
	}
	redirectTo := func(url string, code int, to string) {
		t.Helper()
		w := get("GET", url)
		if loc := string(w.Header().Peek("Location")); w.Code != code || !strings.HasSuffix(loc, to) {
			t.Errorf("%s 应 %d 跳到 %s，得到 %d → %q", url, code, to, w.Code, loc)
		}
	}

	okPage("home", "/")
	okPage("products", "/products.html")
	okPage("products-sorted", "/products.html?sort=asc")
	okPage("about", "/about.html")
	okPage("help", "/help/")
	if len(snap.catalog) > 0 {
		okPage("products-cat", "/products.html?cat="+snap.catalog[0].Key)
	}
	if len(snap.actTabs) > 0 {
		okPage("act", "/act/")
	}
	if len(snap.home.Solutions) > 0 {
		okPage("solution", "/solution/"+snap.home.Solutions[0].Key+".html")
		redirectTo("/solution/no-such-industry.html", 301, "/#solutions")
		redirectTo("/solution/index.html", 301, "/#solutions")
	}
	var artID, kbID int64
	_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT id FROM site_articles WHERE status = 1 ORDER BY pinned DESC, id DESC LIMIT 1`).Scan(&artID)
	_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT id FROM kb_articles WHERE status = 1 AND deleted_at IS NULL ORDER BY id LIMIT 1`).Scan(&kbID)
	if artID > 0 {
		okPage("news", "/news.html")
		okPage("article", "/news/"+itoa(artID)+".html")
		redirectTo("/news-detail.html?id="+itoa(artID), 301, "/news/"+itoa(artID)+".html")
	}
	if kbID > 0 {
		okPage("help-article", "/help/"+itoa(kbID)+".html")
	}

	// 旧地址
	redirectTo("/index.html", 301, "/")
	redirectTo("/product.html", 301, "/products.html")
	redirectTo("/product.html?id=7", 301, snap.shell.Site.BuyURL+"7")
	redirectTo("/act/new-journey.html", 301, "/act/")
	redirectTo("/news-detail.html", 301, "/news.html")

	// 不存在的内容：官网样式的 404
	for _, url := range []string{"/news/999999999.html", "/news/abc.html", "/help/999999999.html"} {
		if w := get("GET", url); w.Code != 404 || !strings.Contains(string(w.Body.Bytes()), "回到首页") {
			t.Errorf("%s 应返回带页头页脚的 404，得到 %d", url, w.Code)
		}
	}
	// 筛选、搜索：参数乱填也要正常出页面
	okPage("products-region", "/products.html?region=%E9%A6%99%E6%B8%AF&sort=asc")
	okPage("help-search", "/help/?q=%E7%B3%BB%E7%BB%9F")
	okPage("help-search-none", "/help/?q=%25_%27%22%3Cscript%3E")
	if w := get("GET", "/help/?q=%3Cscript%3Ealert(1)%3C%2Fscript%3E"); strings.Contains(string(w.Body.Bytes()), "<script>alert(1)") {
		t.Error("搜索词被原样输出到页面里了")
	}

	// 站内搜索：空词、有结果、特殊字符
	okPage("search-empty", "/search.html")
	okPage("search", "/search.html?q=%E9%A6%99%E6%B8%AF")
	okPage("search-odd", "/search.html?q=%25%27%3Cb%3E")

	// 探活用的 HEAD、内置资源
	if w := get("HEAD", "/"); w.Code != 200 {
		t.Errorf("HEAD / 应返回 200，得到 %d", w.Code)
	}
	if w := get("GET", "/_sf/css/site.css"); w.Code != 200 || !strings.Contains(string(w.Header().Peek("Content-Type")), "css") {
		t.Errorf("样式表取不到: %d", w.Code)
	}
	if w := get("GET", "/_sf/../storefront.go"); w.Code != 404 {
		t.Errorf("内置资源不能越出目录，得到 %d", w.Code)
	}
}

func itoa(n int64) string {
	const digits = "0123456789"
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{digits[n%10]}, b...)
	}
	return string(b)
}

func TestBuildProductsPage_Region(t *testing.T) {
	cats := []storefront.Category{
		{Key: "cloud", Products: []storefront.Product{{ID: 1, Region: "香港"}, {ID: 2, Region: "日本"}, {ID: 3}}},
		{Key: "metal", Products: []storefront.Product{{ID: 4, Region: "香港"}}},
	}
	all := buildProductsPage(cats, "", "", "")
	if len(all.Regions) != 2 || all.Regions[0] != "香港" || all.Region != "" || len(all.Products) != 4 {
		t.Fatalf("地区选项应来自全部在售商品: %+v", all)
	}
	hk := buildProductsPage(cats, "", "香港", "")
	if hk.Region != "香港" || len(hk.Products) != 2 {
		t.Fatalf("按地区筛选不对: %+v", hk)
	}
	both := buildProductsPage(cats, "metal", "日本", "")
	if len(both.Products) != 0 || len(both.Regions) != 2 {
		t.Fatalf("分类和地区叠加：物理服务器里没有日本的，应为空，地区选项仍在: %+v", both)
	}
	if got := buildProductsPage(cats, "", "火星", ""); got.Region != "" || len(got.Products) != 4 {
		t.Fatal("不存在的地区应当作「不限」")
	}
}

func TestRegionLineAndSnippet(t *testing.T) {
	desc := "三网回国直连\n地区：香港\nCPU：2 核\n内存：2 GB"
	if got := regionLine(desc); got != "香港" {
		t.Errorf("地区应为 香港，得到 %q", got)
	}
	if got := specLines(desc); len(got) != 2 || got[0] != "CPU|2 核" {
		t.Errorf("地区那一行不该进规格格子: %v", got)
	}
	if regionLine("只有一句简介") != "" {
		t.Error("没写地区的商品地区为空")
	}
	long := "# 标题\n\n" + strings.Repeat("前面的内容", 12) + "重装系统会清空系统盘数据" + strings.Repeat("后面的内容", 30)
	sn := snippet(long, "重装系统")
	if !strings.Contains(sn, "重装系统") || !strings.HasPrefix(sn, "…") || !strings.HasSuffix(sn, "…") || strings.Contains(sn, "#") {
		t.Errorf("片段应围绕关键词、两头带省略号、不带井号: %q", sn)
	}
	if got := snippet("很短的正文", "找不到"); got != "很短的正文" {
		t.Errorf("没命中时取开头: %q", got)
	}
}

// 真库测试：留言入库、藏起来的输入框拦机器人、必填校验；自助领券每人只能领一张、发完为止。
func TestLeadsAndCouponClaim_Live(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	db := globals.DB.Pool
	eng := route.NewEngine(config.NewOptions(nil))
	eng.POST("/api/v1/site/leads", PublicCreateLead)
	post := func(body string) *ut.ResponseRecorder {
		return ut.PerformRequest(eng, "POST", "/api/v1/site/leads", &ut.Body{Body: strings.NewReader(body), Len: len(body)},
			ut.Header{Key: "Content-Type", Value: "application/json"})
	}
	count := func(sql string, args ...any) (n int) {
		if err := db.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Skipf("表还没迁移: %v", err)
		}
		return
	}
	const who = "留言测试-sf"
	defer db.Exec(ctx, `DELETE FROM site_leads WHERE name = $1`, who)
	before := count(`SELECT COUNT(*) FROM site_leads WHERE name = $1`, who)
	if w := post(`{"name":"` + who + `","contact":"sales@example.com","message":"需要 10 台服务器"}`); !strings.Contains(string(w.Body.Bytes()), `"success":true`) {
		t.Fatalf("正常留言应成功: %s", w.Body.Bytes())
	}
	if w := post(`{"name":"` + who + `","contact":"bot@example.com","message":"广告","website":"https://example.com"}`); !strings.Contains(string(w.Body.Bytes()), `"success":true`) {
		t.Errorf("机器人也回成功（不让它知道被识破）: %s", w.Body.Bytes())
	}
	if w := post(`{"name":"` + who + `","contact":"","message":"没留联系方式"}`); strings.Contains(string(w.Body.Bytes()), `"success":true`) {
		t.Error("没填联系方式不该成功")
	}
	if got := count(`SELECT COUNT(*) FROM site_leads WHERE name = $1`, who) - before; got != 1 {
		t.Errorf("三次提交只该入库 1 条（机器人的、缺项的都不入库），实际 %d", got)
	}

	// ---- 自助领券 ----
	var tenantA, tenantB int64
	rows, err := db.Query(ctx, `SELECT id FROM tenants ORDER BY id LIMIT 2`)
	if err == nil {
		for rows.Next() {
			if tenantA == 0 {
				_ = rows.Scan(&tenantA)
			} else {
				_ = rows.Scan(&tenantB)
			}
		}
		rows.Close()
	}
	if tenantA == 0 {
		t.Skip("库里没有租户，跳过领券")
	}
	var tplID int64
	if err := db.QueryRow(ctx, `INSERT INTO coupon_templates (name, type, value, min_order_amount, max_uses_total, max_uses_per_user, status)
		VALUES ('领券测试-sf', 'discount_amount', 10, 0, 1, 1, 1) RETURNING id`).Scan(&tplID); err != nil {
		t.Skipf("seed coupon template: %v", err)
	}
	defer func() {
		_, _ = db.Exec(ctx, `DELETE FROM coupons WHERE template_id = $1`, tplID)
		_, _ = db.Exec(ctx, `DELETE FROM coupon_templates WHERE id = $1`, tplID)
	}()
	svc := coupon_service.Get()
	if got := svc.ClaimForTenant(ctx, tenantA, tplID); got != coupon_service.ClaimOK {
		t.Fatalf("第一次领应成功，得到 %d", got)
	}
	if got := svc.ClaimForTenant(ctx, tenantA, tplID); got != coupon_service.ClaimAlready {
		t.Errorf("同一个客户再领应提示已领过，得到 %d", got)
	}
	if n := count(`SELECT COUNT(*) FROM coupons WHERE template_id = $1 AND tenant_id = $2`, tplID, tenantA); n != 1 {
		t.Errorf("客户名下应只有 1 张，实际 %d", n)
	}
	if tenantB > 0 {
		// 模板发放上限是 1 张，已经被领走了
		if got := svc.ClaimForTenant(ctx, tenantB, tplID); got != coupon_service.ClaimSoldOut {
			t.Errorf("发放上限用完后别的客户应提示已领完，得到 %d", got)
		}
	}
	if got := svc.ClaimForTenant(ctx, tenantA, 999999999); got != coupon_service.ClaimUnavailable {
		t.Errorf("不存在的券应领不了，得到 %d", got)
	}
}
