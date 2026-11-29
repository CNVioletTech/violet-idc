// 官网子页面：产品列表、活动、解决方案详情、新闻列表、文章、帮助中心、关于我们，
// 以及旧官网地址的跳转。首页在 storefront.go。
//
// 页面地址是固定的几个（见 RegisterStorefrontRoutes），筛选、排序、翻页都走查询参数、
// 由服务端渲染——不依赖脚本，搜索引擎和关了脚本的访客看到的是同一份内容。

package sitecms

import (
	"context"
	"fmt"
	"html/template"
	"sort"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/coupon_service"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/storefront"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/cloudwego/hertz/pkg/route"
)

// RegisterStorefrontRoutes 注册官网全部页面与旧地址跳转。
// HEAD 也注册：监控和搜索引擎用它探活，Hertz 不会自动把 HEAD 落到 GET 上。
func RegisterStorefrontRoutes(r route.IRoutes) {
	page := func(path string, h app.HandlerFunc) {
		r.Handle(consts.MethodGet, path, h)
		r.Handle(consts.MethodHead, path, h)
	}
	page("/", PageHome)
	page(storefront.AssetPrefix+"*filepath", storefront.AssetHandler())
	page("/products.html", PageProducts)
	page("/act", PageAct)
	page("/act/", PageAct)
	page("/act/:name", PageActSub)
	page("/solution/:name", PageSolution)
	page("/news.html", PageNews)
	page("/news/:name", PageArticle)
	page("/help", PageHelp)
	page("/help/", PageHelp)
	page("/help/:name", PageHelpArticle)
	page("/about.html", PageAbout)
	page("/search.html", PageSearch)

	// 旧官网（2.5.0.0 之前）的地址：收藏夹和搜索引擎里还有，跳到对应的新页面
	redirect := func(from string, to func(c *app.RequestContext) string) {
		r.GET(from, func(ctx context.Context, c *app.RequestContext) {
			c.Redirect(consts.StatusMovedPermanently, []byte(to(c)))
		})
	}
	fixed := func(to string) func(*app.RequestContext) string {
		return func(*app.RequestContext) string { return to }
	}
	redirect("/index.html", fixed("/"))
	redirect("/product.html", func(c *app.RequestContext) string {
		// 旧商品页 /product.html?id=12 → 选购页
		if id, err := strconv.ParseInt(c.Query("id"), 10, 64); err == nil && id > 0 {
			return storefrontSnapshot(context.Background()).shell.Site.BuyURL + strconv.FormatInt(id, 10)
		}
		return "/products.html"
	})
	redirect("/news-detail.html", func(c *app.RequestContext) string {
		if id, err := strconv.ParseInt(c.Query("id"), 10, 64); err == nil && id > 0 {
			return "/news/" + strconv.FormatInt(id, 10) + ".html"
		}
		return "/news.html"
	})
}

func dbReady(c *app.RequestContext) bool {
	if globals.DB == nil || globals.DB.Pool == nil {
		pageUnavailable(c)
		return false
	}
	return true
}

// newPage 取全站数据并起一个页面对象；current 是这一页在导航里对应的地址（用来高亮）。
func newPage(ctx context.Context, name, current string) (*sfSnapshot, *storefront.Page) {
	snap := storefrontSnapshot(ctx)
	p := &storefront.Page{Shell: snap.shell}
	p.Page = name
	// 导航是快照里共用的切片，高亮要改在副本上
	p.Nav = make([]storefront.NavItem, len(snap.shell.Nav))
	copy(p.Nav, snap.shell.Nav)
	for i := range p.Nav {
		if current != "" && strings.HasPrefix(p.Nav[i].Link, current) {
			p.Nav[i].Active = true
		}
	}
	return snap, p
}

func renderPage(ctx context.Context, c *app.RequestContext, tpl string, p *storefront.Page) {
	html, err := storefront.Render(tpl, p)
	if err != nil {
		hlog.CtxErrorf(ctx, "storefront: 页面 %s 渲染失败: %v", tpl, err)
		pageUnavailable(c)
		return
	}
	writePage(c, html)
}

// notFound 官网样式的 404（带页头页脚，访客还能接着逛）。
func notFound(ctx context.Context, c *app.RequestContext, msg string) {
	_, p := newPage(ctx, "notfound", "")
	p.NotFound, p.Title = msg, "页面不存在"
	html, err := storefront.Render("notfound", p)
	if err != nil {
		c.AbortWithStatus(consts.StatusNotFound)
		return
	}
	writePage(c, html)
	if c.Response.StatusCode() == consts.StatusOK {
		c.SetStatusCode(consts.StatusNotFound)
	}
}

// htmlName 「xxx.html」→「xxx」；不是 .html 结尾返回空。
func htmlName(c *app.RequestContext) string {
	n := c.Param("name")
	if !strings.HasSuffix(n, ".html") {
		return ""
	}
	return strings.TrimSuffix(n, ".html")
}

/* ---------- 产品列表 ---------- */

// fetchCatalog 产品列表页的全部分类与商品。后台配了官网商品白名单就按白名单的分类来
// （运营特意只放这些），没配则取全部已启用、有在售商品的一级分类。每个分类不截断商品数。
func fetchCatalog(ctx context.Context, site storefront.Site) []storefront.Category {
	var wl homeProductsWhitelist
	var payload string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(payload::text,'{}') FROM site_blocks
		 WHERE block_key = 'home_products' AND status = 1`).Scan(&payload); err == nil {
		_ = sonic.UnmarshalString(payload, &wl)
	}
	var picks []homeCategoryPick
	for _, c := range wl.Categories {
		if c.Id > 0 {
			picks = append(picks, homeCategoryPick{Id: c.Id, Name: c.Name, Icon: c.Icon, Tagline: c.Tagline, Products: c.Products})
		}
	}
	if len(picks) == 0 {
		for _, id := range autoCategoryIDs(ctx, 30) {
			picks = append(picks, homeCategoryPick{Id: id})
		}
	}
	var out []storefront.Category
	for _, pk := range picks {
		root, _, groupOf, ok := loadCategorySubtree(ctx, pk.Id)
		if !ok {
			continue
		}
		var items []homeProductItem
		if len(pk.Products) > 0 {
			items = productsByIDs(ctx, pk.Products)
		} else {
			ids := make([]int64, 0, len(groupOf))
			for id := range groupOf {
				ids = append(ids, id)
			}
			items = productsInCategories(ctx, ids)
		}
		if len(items) == 0 {
			continue
		}
		cat := storefront.Category{Key: root.Code, Name: firstNonEmpty(pk.Name, root.Name), Icon: firstNonEmpty(pk.Icon, root.Icon), Tagline: pk.Tagline}
		for _, it := range items {
			p := sfProduct(site, it)
			p.Category = cat.Name
			cat.Products = append(cat.Products, p)
		}
		cat.MinPrice, _ = minPrice(cat.Products)
		out = append(out, cat)
	}
	return out
}

func priceOf(p storefront.Product) float64 {
	v, err := strconv.ParseFloat(p.Price, 64)
	if err != nil {
		return -1
	}
	return v
}

// buildProductsPage 纯函数：按分类与排序参数出列表（方便单测）。
func buildProductsPage(cats []storefront.Category, catKey, region, sortBy string) *storefront.ProductsPage {
	pp := &storefront.ProductsPage{Categories: cats}
	seen := map[string]bool{}
	for i := range cats {
		pp.Total += len(cats[i].Products)
		if catKey != "" && cats[i].Key == catKey {
			pp.Cur = &cats[i]
		}
		// 地区选项取自全部在售商品，不随当前分类变：切分类时已选的地区还在
		for _, p := range cats[i].Products {
			if p.Region != "" && !seen[p.Region] && len(pp.Regions) < 20 {
				seen[p.Region] = true
				pp.Regions = append(pp.Regions, p.Region)
			}
		}
	}
	var all []storefront.Product
	if pp.Cur != nil {
		all = pp.Cur.Products
	} else {
		for _, c := range cats {
			all = append(all, c.Products...)
		}
	}
	if seen[region] {
		pp.Region = region
	}
	for _, p := range all {
		if pp.Region == "" || p.Region == pp.Region {
			pp.Products = append(pp.Products, p)
		}
	}
	if sortBy == "asc" || sortBy == "desc" {
		pp.Sort = sortBy
		sort.SliceStable(pp.Products, func(i, j int) bool {
			a, b := priceOf(pp.Products[i]), priceOf(pp.Products[j])
			// 没有价格的（面议）永远排最后
			if a < 0 || b < 0 {
				return b < 0 && a >= 0
			}
			if sortBy == "asc" {
				return a < b
			}
			return a > b
		})
	}
	return pp
}

// PageProducts GET /products.html?cat=&sort=
func PageProducts(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	snap, p := newPage(ctx, "products", "/products.html")
	p.Products = buildProductsPage(snap.catalog, c.Query("cat"), c.Query("region"), c.Query("sort"))
	p.Title, p.Canonical = "全部产品", "/products.html"
	if cur := p.Products.Cur; cur != nil {
		p.Title, p.Canonical = cur.Name, "/products.html?cat="+cur.Key
		p.Desc = cur.Tagline
	}
	renderPage(ctx, c, "products", p)
}

/* ---------- 活动 ---------- */

// actItemView 活动条目解析后的样子：列表卡片 + 详情页内容。
type actItemView struct {
	Key     string
	Deal    storefront.Deal
	Content string
	PIDs    []int64
}

type actTabView struct {
	Name, Desc string
	Items      []actItemView
}

// parseActivities 把「最新活动」内容块解析成页签与条目，并定好每条点了去哪：
// 关联了单个商品 → 该商品选购页（卡片上显示起价）；填了链接 → 该链接；
// 填了活动页说明或活动页商品 → 自动生成的活动详情页；都没有 → 活动页自己。
func parseActivities(ctx context.Context, site storefront.Site, blocks map[string]blockRaw) (tabs []actTabView, endsAt int64, extra actExtra) {
	var in struct {
		EndsAt string `json:"ends_at"`
		// 以下三项 2.5.0.0 新增：活动开始时间（限量进度从这时起算）、可领取的优惠券模板、活动规则（每行一条）
		StartsAt string  `json:"starts_at"`
		Coupons  []int64 `json:"coupons"`
		Rules    string  `json:"rules"`
		Tabs     []struct {
			Key   string `json:"key"`
			Name  string `json:"name"`
			Desc  string `json:"desc"`
			Items []struct {
				Key       string  `json:"key"`
				Tag       string  `json:"tag"`
				Title     string  `json:"title"`
				Desc      string  `json:"desc"`
				Note      string  `json:"note"`
				Link      string  `json:"link"`
				ProductId int64   `json:"product_id"`
				Products  []int64 `json:"products"`
				Content   string  `json:"content"`
				// Limit 限量台数（2.5.0.0）：填了且关联了商品，卡片上显示「已抢 xx%」
				Limit int `json:"limit"`
			} `json:"items"`
		} `json:"tabs"`
	}
	if !decodeBlock(ctx, blocks, "activities", &in) {
		return nil, 0, actExtra{}
	}
	var limited []int64
	var ids []int64
	for _, t := range in.Tabs {
		for _, it := range t.Items {
			if it.ProductId > 0 {
				ids = append(ids, it.ProductId)
				if it.Limit > 0 {
					limited = append(limited, it.ProductId)
				}
			}
		}
	}
	sold := soldSince(ctx, limited, in.StartsAt)
	prices := map[int64]homeProductItem{}
	if len(ids) > 0 {
		for _, p := range productsByIDs(ctx, ids) {
			prices[p.Id] = p
		}
	}
	for ti, t := range in.Tabs {
		tab := actTabView{Name: t.Name, Desc: t.Desc}
		tkey := firstNonEmpty(t.Key, "tab"+strconv.Itoa(ti))
		for j, it := range t.Items {
			if strings.TrimSpace(it.Title) == "" {
				continue
			}
			// 出厂数据没有 key：与后台同一套补法（分类-序号），保存前后地址一致
			key := firstNonEmpty(it.Key, tkey+"-"+strconv.Itoa(j+1))
			v := actItemView{Key: key, Content: it.Content, PIDs: it.Products,
				Deal: storefront.Deal{Title: it.Title, Tag: it.Tag, Desc: it.Desc, Note: it.Note}}
			switch p, ok := prices[it.ProductId]; {
			case ok:
				v.Deal.Price, v.Deal.Cycle = p.Price, p.Cycle
				v.Deal.Link = site.BuyURL + strconv.FormatInt(p.Id, 10)
				if it.Limit > 0 {
					v.Deal.Limit = it.Limit
					v.Deal.Pct = min(100, sold[p.Id]*100/it.Limit)
				}
			case strings.TrimSpace(it.Link) != "" && !isLegacyActLink(it.Link):
				v.Deal.Link = it.Link
			case strings.TrimSpace(it.Content) != "" || len(it.Products) > 0:
				v.Deal.Link = "/act/detail.html?key=" + key
			default:
				v.Deal.Link = "/act/"
			}
			tab.Items = append(tab.Items, v)
		}
		if len(tab.Items) > 0 {
			tabs = append(tabs, tab)
		}
	}
	extra.Coupons = claimableCoupons(ctx, in.Coupons)
	for _, l := range strings.Split(strings.ReplaceAll(in.Rules, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" && len(extra.Rules) < 12 {
			extra.Rules = append(extra.Rules, l)
		}
	}
	return tabs, parseEndsAt(in.EndsAt), extra
}

// actExtra 活动页除条目之外的内容。
type actExtra struct {
	Coupons []storefront.CouponCard
	Rules   []string
}

// soldSince 一批商品从活动开始以来真实卖出的台数（已付款订单里的数量之和）。
// 没填开始时间按最近 30 天算。只在条目设了限量时才查。
func soldSince(ctx context.Context, productIDs []int64, startsAt string) map[int64]int {
	out := map[int64]int{}
	if len(productIDs) == 0 {
		return out
	}
	since := time.Now().AddDate(0, 0, -30)
	loc := time.FixedZone("CST", 8*3600)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, strings.TrimSpace(startsAt), loc); err == nil {
			since = t
			break
		}
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT oi.product_id, COALESCE(SUM(oi.quantity), 0)
		FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.status = 1 AND o.paid_at >= $2 AND oi.product_id = ANY($1)
		GROUP BY oi.product_id`, productIDs, since)
	if err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 查询活动商品销量失败（进度条按 0 显示）: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

// claimableCoupons 活动页上展示的可领取优惠券：后台「最新活动」里勾的模板，
// 只留启用中、没过有效期的；按勾选顺序，最多 6 张。
func claimableCoupons(ctx context.Context, ids []int64) []storefront.CouponCard {
	if len(ids) == 0 {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, name, type, value::text, COALESCE(min_order_amount::text,'0'), COALESCE(valid_days,0),
		       COALESCE(to_char(valid_to,'YYYY-MM-DD'),'')
		FROM coupon_templates
		WHERE id = ANY($1) AND status = 1 AND (valid_to IS NULL OR valid_to > NOW())
		ORDER BY array_position($1, id) LIMIT 6`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 查询可领取优惠券失败: %v", err)
		return nil
	}
	defer rows.Close()
	var out []storefront.CouponCard
	for rows.Next() {
		var c storefront.CouponCard
		var typ, value, minAmt, validTo string
		var days int
		if rows.Scan(&c.ID, &c.Name, &typ, &value, &minAmt, &days, &validTo) != nil {
			continue
		}
		switch typ {
		case "discount_rate":
			// 库里存的是「减百分之几」：10 = 打 9 折
			v, err := strconv.ParseFloat(value, 64)
			if err != nil || v <= 0 || v >= 100 {
				continue
			}
			c.IsRate, c.Amount = true, trimPrice(strconv.FormatFloat((100-v)/10, 'f', 1, 64))
		case "discount_amount", "credit":
			c.Amount = trimPrice(value)
		default:
			continue // 免费试用这类没有面额的不上活动页
		}
		if m := trimPrice(minAmt); m != "" && m != "0" {
			c.Cond = "订单满 " + m + " 元可用"
		} else {
			c.Cond = "无使用门槛"
		}
		switch {
		case days > 0:
			c.Valid = "领取后 " + strconv.Itoa(days) + " 天内有效"
		case validTo != "":
			c.Valid = validTo + " 前有效"
		}
		out = append(out, c)
	}
	return out
}

// isLegacyActLink 旧官网模板自带的活动页地址（两个写死的专题页、带 key 的详情页、首页锚点）。
// 这些页面已经不存在了，条目上留着的旧链接不能再用，按「没填链接」处理。
func isLegacyActLink(u string) bool {
	u = strings.TrimSpace(u)
	return strings.HasPrefix(u, "/act/new-journey.html") || strings.HasPrefix(u, "/act/server-first-purchase.html") ||
		strings.HasPrefix(u, "/act/detail.html") || strings.HasPrefix(u, "/act/index.html") || u == "/#news"
}

// sfActivityFromTabs 首页「限时特惠」：第一条是大卡，其后的（跨页签，最多 4 条）是小卡。
func sfActivityFromTabs(tabs []actTabView, endsAt int64) *storefront.Activity {
	var all []actItemView
	for _, t := range tabs {
		all = append(all, t.Items...)
	}
	if len(all) == 0 {
		return nil
	}
	first := all[0].Deal
	act := &storefront.Activity{Title: first.Title, Desc: first.Desc, Tag: first.Tag, Link: "/act/", EndsAt: endsAt}
	for _, it := range all[1:] {
		act.Deals = append(act.Deals, it.Deal)
		if len(act.Deals) == 4 {
			break
		}
	}
	return act
}

// PageAct GET /act/
func PageAct(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	snap, p := newPage(ctx, "act", "/act")
	if len(snap.actTabs) == 0 {
		notFound(ctx, c, "暂时没有进行中的活动")
		return
	}
	first := snap.actTabs[0].Items[0]
	ap := &storefront.ActPage{Hero: &storefront.Activity{Title: first.Deal.Title, Desc: first.Deal.Desc, Tag: first.Deal.Tag, Link: first.Deal.Link, EndsAt: snap.actEndsAt}}
	if ap.Hero.Link == "/act/" {
		ap.Hero.Link = snap.shell.Site.CatalogURL
	}
	for ti, t := range snap.actTabs {
		sec := storefront.ActSection{Name: t.Name, Desc: t.Desc}
		for i, it := range t.Items {
			if ti == 0 && i == 0 {
				continue // 第一条已经做成了页头，下面不再重复一张卡
			}
			sec.Items = append(sec.Items, it.Deal)
		}
		if len(sec.Items) > 0 {
			ap.Sections = append(ap.Sections, sec)
		}
	}
	ap.Coupons, ap.Rules = snap.actExtra.Coupons, snap.actExtra.Rules
	p.Act, p.Title, p.Canonical = ap, "最新活动", "/act/"
	p.CTA.Gift = true
	renderPage(ctx, c, "act", p)
}

// PageActSub GET /act/:name —— 活动详情（/act/detail.html?key=）与旧专题页的跳转。
func PageActSub(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	if c.Param("name") != "detail.html" {
		// 旧官网的 /act/index.html、两个写死的专题页
		c.Redirect(consts.StatusMovedPermanently, []byte("/act/"))
		return
	}
	snap, p := newPage(ctx, "act", "/act")
	key := c.Query("key")
	for _, t := range snap.actTabs {
		for _, it := range t.Items {
			if it.Key != key {
				continue
			}
			d := &storefront.ActDetail{Title: it.Deal.Title, Desc: it.Deal.Desc, Tag: it.Deal.Tag, Note: it.Deal.Note,
				Content: storefront.MiniMarkdown(it.Content)}
			if len(it.PIDs) > 0 {
				for _, pr := range productsByIDs(ctx, it.PIDs) {
					d.Products = append(d.Products, sfProduct(snap.shell.Site, pr))
				}
			}
			p.ActItem, p.Title, p.Desc = d, it.Deal.Title, it.Deal.Desc
			renderPage(ctx, c, "act-detail", p)
			return
		}
	}
	c.Redirect(consts.StatusFound, []byte("/act/"))
}

/* ---------- 解决方案 ---------- */

// PageSolution GET /solution/<标识>.html
func PageSolution(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	snap, p := newPage(ctx, "solution", "/solution")
	key := htmlName(c)
	for i, s := range snap.home.Solutions {
		if s.Key == key {
			p.Solution = &storefront.SolutionPage{Solution: s, Index: i, All: snap.home.Solutions}
			p.Title, p.Desc, p.Canonical = s.Title, s.Desc, "/solution/"+s.Key+".html"
			renderPage(ctx, c, "solution", p)
			return
		}
	}
	// 旧官网写死的行业页（finance.html、retail.html…）和 /solution/index.html：
	// 标识已不存在，回首页的解决方案区；一个方案都没有就回首页
	to := "/"
	if len(snap.home.Solutions) > 0 {
		to = "/#solutions"
	}
	c.Redirect(consts.StatusMovedPermanently, []byte(to))
}

/* ---------- 新闻 ---------- */

const newsPageSize = 10

func scanArticles(ctx context.Context, sql string, args ...any) []storefront.Article {
	rows, err := globals.DB.Pool.Query(ctx, sql, args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query articles failed: %v", err)
		return nil
	}
	defer rows.Close()
	var out []storefront.Article
	for rows.Next() {
		var a storefront.Article
		if rows.Scan(&a.ID, &a.Category, &a.Title, &a.Summary, &a.Date, &a.Cover, &a.Views) == nil {
			a.URL = "/news/" + strconv.FormatInt(a.ID, 10) + ".html"
			out = append(out, a)
		}
	}
	return out
}

const articleCols = `id, category, title, COALESCE(summary,''), COALESCE(to_char(published_at,'YYYY-MM-DD'),''), COALESCE(cover_url,''), views`

func hotArticles(ctx context.Context) []storefront.Article {
	return scanArticles(ctx, `SELECT `+articleCols+` FROM site_articles WHERE status = 1 ORDER BY views DESC, id DESC LIMIT 5`)
}

// pageList 页码条：当前页前后各两页。
func pageList(cur, total int) []int {
	var out []int
	for i := cur - 2; i <= cur+2; i++ {
		if i >= 1 && i <= total {
			out = append(out, i)
		}
	}
	return out
}

// PageNews GET /news.html?category=&page=
func PageNews(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	_, p := newPage(ctx, "news", "/news.html")
	cat := strings.TrimSpace(c.Query("category"))
	pageNo, _ := strconv.Atoi(c.Query("page"))
	if pageNo < 1 {
		pageNo = 1
	}
	where, args := "WHERE status = 1", []any{}
	if cat != "" {
		where += " AND category = $1"
		args = append(args, cat)
	}
	var total int
	if err := globals.DB.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM site_articles "+where, args...).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "sitecms: count articles failed: %v", err)
		pageUnavailable(c)
		return
	}
	if total == 0 && cat == "" {
		notFound(ctx, c, "还没有发布新闻")
		return
	}
	pages := (total + newsPageSize - 1) / newsPageSize
	if pageNo > pages && pages > 0 {
		pageNo = pages
	}
	np := &storefront.NewsPage{Cur: cat, Page: pageNo, Pages: pageList(pageNo, pages)}
	if pageNo > 1 {
		np.Prev = pageNo - 1
	}
	if pageNo < pages {
		np.Next = pageNo + 1
	}
	args = append(args, newsPageSize, (pageNo-1)*newsPageSize)
	np.Articles = scanArticles(ctx, `SELECT `+articleCols+` FROM site_articles `+where+
		` ORDER BY pinned DESC, published_at DESC NULLS LAST, id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if rows, err := globals.DB.Pool.Query(ctx, `SELECT category FROM site_articles WHERE status = 1 AND category <> '' GROUP BY category ORDER BY COUNT(*) DESC, category LIMIT 8`); err == nil {
		for rows.Next() {
			var s string
			if rows.Scan(&s) == nil {
				np.Categories = append(np.Categories, s)
			}
		}
		rows.Close()
	}
	p.News, p.Title, p.Canonical = np, "新闻与公告", "/news.html"
	p.SideArticles, p.SideTitle = hotArticles(ctx), "热门文章"
	renderPage(ctx, c, "news", p)
}

// PageArticle GET /news/<编号>.html
func PageArticle(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	id, _ := strconv.ParseInt(htmlName(c), 10, 64)
	_, p := newPage(ctx, "article", "/news.html")
	var a storefront.Article
	var content string
	if id <= 0 || globals.DB.Pool.QueryRow(ctx, `SELECT `+articleCols+`, COALESCE(content,'') FROM site_articles WHERE id = $1 AND status = 1`, id).
		Scan(&a.ID, &a.Category, &a.Title, &a.Summary, &a.Date, &a.Cover, &a.Views, &content) != nil {
		notFound(ctx, c, "文章不存在或已下线")
		return
	}
	// 浏览量自增用独立 UPDATE：计数不准可接受，不能因为它拖慢或弄坏详情页
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE site_articles SET views = views + 1 WHERE id = $1`, id); err != nil {
		hlog.CtxWarnf(ctx, "sitecms: incr views failed id=%d: %v", id, err)
	}
	a.URL = "/news/" + strconv.FormatInt(a.ID, 10) + ".html"
	// 正文在保存时净化过；输出前再过一遍，库里万一有老数据或被直接改过也不会带出脚本
	ap := &storefront.ArticlePage{Article: a, Content: template.HTML(sanitizeHTML(content)), ParentName: "新闻与公告", ParentURL: "/news.html"}
	if prev := scanArticles(ctx, `SELECT `+articleCols+` FROM site_articles WHERE status = 1 AND id > $1 ORDER BY id ASC LIMIT 1`, id); len(prev) > 0 {
		ap.Prev = &prev[0]
	}
	if next := scanArticles(ctx, `SELECT `+articleCols+` FROM site_articles WHERE status = 1 AND id < $1 ORDER BY id DESC LIMIT 1`, id); len(next) > 0 {
		ap.Next = &next[0]
	}
	p.Article, p.Title, p.Desc, p.Canonical = ap, a.Title, a.Summary, a.URL
	p.SideArticles, p.SideTitle = hotArticles(ctx), "热门文章"
	renderPage(ctx, c, "article", p)
}

/* ---------- 帮助中心（文档直接用知识库 kb_articles） ---------- */

func kbArticles(ctx context.Context) []storefront.Article {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, COALESCE(category,''), title, views FROM kb_articles
		WHERE status = 1 AND deleted_at IS NULL ORDER BY sort_order ASC, id ASC LIMIT 500`)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query kb failed: %v", err)
		return nil
	}
	defer rows.Close()
	var out []storefront.Article
	for rows.Next() {
		var a storefront.Article
		if rows.Scan(&a.ID, &a.Category, &a.Title, &a.Views) == nil {
			a.URL = "/help/" + strconv.FormatInt(a.ID, 10) + ".html"
			out = append(out, a)
		}
	}
	return out
}

// groupKB 按分类分组，每组在帮助中心首页列前 6 篇。
func groupKB(arts []storefront.Article) (groups []storefront.HelpGroup) {
	idx := map[string]int{}
	for _, a := range arts {
		name := firstNonEmpty(a.Category, "其它")
		i, ok := idx[name]
		if !ok {
			i = len(groups)
			idx[name] = i
			groups = append(groups, storefront.HelpGroup{Name: name})
		}
		groups[i].Count++
		if len(groups[i].Articles) < 6 {
			groups[i].Articles = append(groups[i].Articles, a)
		}
	}
	return groups
}

// PageHelp GET /help/
func PageHelp(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	snap, p := newPage(ctx, "help", "/help")
	arts := kbArticles(ctx)
	p.Help = &storefront.HelpPage{Cards: snap.home.HelpCards, FAQs: snap.faqs, Groups: groupKB(arts), Total: len(arts)}
	p.Title, p.Canonical = "帮助中心", "/help/"
	if q := clip(c.Query("q"), 40); q != "" {
		p.Help.Query, p.Help.Results = q, searchKB(ctx, q)
		p.Title = "搜索：" + q
	}
	renderPage(ctx, c, "help", p)
}

// PageHelpArticle GET /help/<编号>.html
func PageHelpArticle(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	id, _ := strconv.ParseInt(htmlName(c), 10, 64)
	_, p := newPage(ctx, "article", "/help")
	var a storefront.Article
	var content string
	if id <= 0 || globals.DB.Pool.QueryRow(ctx, `
		SELECT id, COALESCE(category,''), title, COALESCE(content,''), views FROM kb_articles
		WHERE id = $1 AND status = 1 AND deleted_at IS NULL`, id).Scan(&a.ID, &a.Category, &a.Title, &content, &a.Views) != nil {
		notFound(ctx, c, "文档不存在或已下线")
		return
	}
	// kb_articles 不挂 updated_at 触发器（见 CLAUDE.md），浏览量自增不会动「更新时间」
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE kb_articles SET views = views + 1 WHERE id = $1`, id); err != nil {
		hlog.CtxWarnf(ctx, "sitecms: incr kb views failed id=%d: %v", id, err)
	}
	a.URL = "/help/" + strconv.FormatInt(a.ID, 10) + ".html"
	ap := &storefront.ArticlePage{Article: a, Content: storefront.MiniMarkdown(content), ParentName: "帮助中心", ParentURL: "/help/"}
	// 右侧放同分类的其它文档
	for _, o := range kbArticles(ctx) {
		if o.ID != a.ID && o.Category == a.Category && len(p.SideArticles) < 6 {
			p.SideArticles = append(p.SideArticles, o)
		}
	}
	p.SideTitle = "同类文档"
	p.Article, p.Title, p.Canonical = ap, a.Title, a.URL
	renderPage(ctx, c, "article", p)
}

/* ---------- 关于我们 ---------- */

// PageAbout GET /about.html
func PageAbout(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	snap, p := newPage(ctx, "about", "/about.html")
	ab := *snap.about
	ab.Stats, ab.Certs = snap.home.Stats, snap.home.Certs
	p.About, p.Title, p.Canonical = &ab, "关于我们", "/about.html"
	renderPage(ctx, c, "about", p)
}

/* ---------- 给控制台访客页用的页头页脚 ---------- */

// PublicShell GET /api/v1/site/shell
// 返回官网页头、页脚的 HTML 与样式表地址。控制台在访客（未登录）浏览商品目录、选购、
// 购物车时把它们套在页面上下，替掉后台式的侧栏和顶栏。HTML 由与官网同一套模板渲染。
func PublicShell(ctx context.Context, c *app.RequestContext) {
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	_, p := newPage(ctx, "shell", "/products.html")
	header, footer, err := storefront.RenderShell(p)
	if err != nil {
		hlog.CtxErrorf(ctx, "storefront: 页头页脚渲染失败: %v", err)
		utils.Error(ctx, c, code.SystemError)
		return
	}
	// 页头页脚里带着品牌色（brand_css）和站名，和 bootstrap 一样不让浏览器留旧副本
	c.Response.Header.Set("Cache-Control", publicSiteCacheControl)
	utils.Ok(ctx, c, code.Success, map[string]string{
		"css":       storefront.AssetURL("css/site.css"),
		"brand_css": storefront.BrandCSS(p.Site.Brand),
		"header":    header,
		"footer":    footer,
	})
}

// PageNotFound 没有任何路由认领的页面地址：官网样式的 404。挂在 webassets 的兜底上。
func PageNotFound(ctx context.Context, c *app.RequestContext) {
	if globals.DB == nil || globals.DB.Pool == nil {
		c.AbortWithStatus(consts.StatusNotFound)
		return
	}
	notFound(ctx, c, "")
}

// searchKB 在帮助文档的标题和正文里找关键词（不分大小写），标题命中的排前面，最多 30 篇。
// 关键词里的 % 和 _ 当普通字符，不当通配符。
func searchKB(ctx context.Context, q string) []storefront.Article {
	pat := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, COALESCE(category,''), title, COALESCE(content,''), views FROM kb_articles
		WHERE status = 1 AND deleted_at IS NULL AND (title ILIKE $1 OR content ILIKE $1)
		ORDER BY (title ILIKE $1) DESC, sort_order ASC, id ASC LIMIT 30`, pat)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: search kb failed: %v", err)
		return nil
	}
	defer rows.Close()
	var out []storefront.Article
	for rows.Next() {
		var a storefront.Article
		var content string
		if rows.Scan(&a.ID, &a.Category, &a.Title, &content, &a.Views) == nil {
			a.URL = "/help/" + strconv.FormatInt(a.ID, 10) + ".html"
			a.Summary = snippet(content, q)
			out = append(out, a)
		}
	}
	return out
}

// snippet 正文里关键词附近的一小段（约 80 字），命中不了就取开头。去掉标题井号和粗体星号。
func snippet(content, q string) string {
	text := strings.Join(strings.Fields(strings.NewReplacer("#", " ", "**", "").Replace(content)), " ")
	r := []rune(text)
	if len(r) == 0 {
		return ""
	}
	start := 0
	if i := strings.Index(strings.ToLower(text), strings.ToLower(q)); i >= 0 {
		start = max(0, len([]rune(text[:i]))-20)
	}
	end := min(len(r), start+80)
	out := string(r[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(r) {
		out += "…"
	}
	return out
}

/* ---------- 活动页领券 ---------- */

// ClaimCoupon POST /api/v1/site/coupons/claim  {template_id}
// 客户在官网活动页自己领券。只有后台「最新活动」里勾了的优惠券能领——
// 不然任何登录用户都能拿模板编号来领后台没打算公开发的券。
func ClaimCoupon(ctx context.Context, c *app.RequestContext) {
	var body struct {
		TemplateId int64 `json:"template_id"`
	}
	if err := bindJSON(c, &body); err != nil || body.TemplateId <= 0 {
		utils.BadRequest(ctx, c, fmt.Errorf("缺少要领取的优惠券"))
		return
	}
	tenantID := middleware.TenantIDFromRequest(c)
	if tenantID <= 0 {
		utils.Error(ctx, c, code.CouponUserIdentityMissing)
		return
	}
	allowed := false
	for _, cp := range storefrontSnapshot(ctx).actExtra.Coupons {
		if cp.ID == body.TemplateId {
			allowed = true
			break
		}
	}
	if !allowed {
		utils.BadRequest(ctx, c, fmt.Errorf("这张券现在领不了"))
		return
	}
	result := map[coupon_service.ClaimResult]string{
		coupon_service.ClaimOK: "ok", coupon_service.ClaimAlready: "claimed", coupon_service.ClaimSoldOut: "soldout",
	}[coupon_service.Get().ClaimForTenant(ctx, tenantID, body.TemplateId)]
	if result == "" {
		utils.BadRequest(ctx, c, fmt.Errorf("这张券现在领不了，请稍后再试"))
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]string{"result": result})
}

/* ---------- 留言（销售线索） ---------- */

// PublicCreateLead POST /api/v1/site/leads  {name, contact, message}
// 「关于我们」页的留言表单。匿名可提交，所以：按 IP 限频（路由上挂了限流）、每项限长、
// 表单里藏一个真人看不见的输入框（website）——填了的当机器人，照常回成功但不入库。
func PublicCreateLead(ctx context.Context, c *app.RequestContext) {
	var body struct {
		Name    string `json:"name"`
		Contact string `json:"contact"`
		Message string `json:"message"`
		Website string `json:"website"`
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	name, contact, msg := clip(body.Name, 20), clip(body.Contact, 50), clip(body.Message, 500)
	if name == "" || contact == "" || msg == "" {
		utils.BadRequest(ctx, c, fmt.Errorf("称呼、联系方式和需求描述都要填"))
		return
	}
	if strings.TrimSpace(body.Website) == "" {
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO site_leads (name, contact, message, ip, status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 0, NOW(), NOW())`, name, contact, msg, c.ClientIP()); err != nil {
			hlog.CtxErrorf(ctx, "sitecms: save lead failed: %v", err)
			utils.Error(ctx, c, code.CreateFailed)
			return
		}
		go notifyLead(name, contact, msg)
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminListLeads GET /v1/admin/site/leads?status=&page=&limit=
func AdminListLeads(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	where, args := "", []any{}
	if st := c.Query("status"); st == "0" || st == "1" {
		where = " WHERE status = $1"
		args = append(args, st)
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM site_leads"+where, args...).Scan(&total); err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	args = append(args, limit, (page-1)*limit)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, name, contact, message, COALESCE(ip,''), status, COALESCE(remark,''), to_char(created_at,'YYYY-MM-DD HH24:MI')
		FROM site_leads`+where+` ORDER BY id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id                                      int64
			name, contact, msg, ip, remark, created string
			status                                  int16
		)
		if rows.Scan(&id, &name, &contact, &msg, &ip, &status, &remark, &created) == nil {
			list = append(list, map[string]any{"id": id, "name": name, "contact": contact, "message": msg, "ip": ip,
				"status": status, "remark": remark, "created_at": created})
		}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// AdminUpdateLead PUT /v1/admin/site/leads/:id  {status, remark}  标记已处理 / 写跟进备注
func AdminUpdateLead(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	var body struct {
		Status int16  `json:"status"`
		Remark string `json:"remark"`
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if body.Status != 0 && body.Status != 1 {
		utils.BadRequest(ctx, c, fmt.Errorf("状态只能是未处理或已处理"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE site_leads SET status = $2, remark = NULLIF($3,''), updated_at = NOW() WHERE id = $1`,
		id, body.Status, clip(body.Remark, 200)); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminDeleteLead DELETE /v1/admin/site/leads/:id
func AdminDeleteLead(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM site_leads WHERE id = $1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// notifyLead 新留言通知运营：发到「站点信息 › 客服邮箱」，以及已启用的钉钉 / 企微 / Webhook。
// 放在后台做，通知发不出去不影响访客那边显示「已收到」；一个通知渠道都没配就只是不发。
func notifyLead(name, contact, msg string) {
	defer func() { _ = recover() }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	notify_service.Dispatch(ctx, &notify_service.Notice{
		Event:     notify_service.EventSiteLead,
		Subject:   "官网新留言：" + name,
		Content:   "称呼：" + name + "\n联系方式：" + contact + "\n需求描述：" + msg + "\n\n请到后台「官网管理 › 内容管理 › 客户留言」跟进。",
		Vars:      map[string]string{"lead_name": name, "lead_contact": contact, "lead_message": msg},
		ToEmail:   strings.TrimSpace(fetchConfigs(ctx)["contact.email"]),
		SkipNoRcp: true,
	})
}

/* ---------- 站内搜索 ---------- */

// PageSearch GET /search.html?q=
// 导航栏搜索框：在在售商品（名称、简介、分类）、帮助文档、新闻里找。
func PageSearch(ctx context.Context, c *app.RequestContext) {
	if !dbReady(c) {
		return
	}
	snap, p := newPage(ctx, "search", "")
	q := clip(c.Query("q"), 40)
	sp := &storefront.SearchPage{Query: q}
	if q != "" {
		lq := strings.ToLower(q)
		for _, cat := range snap.catalog {
			for _, pr := range cat.Products {
				if len(sp.Products) < 12 && (strings.Contains(strings.ToLower(pr.Name), lq) || strings.Contains(strings.ToLower(pr.Desc), lq) ||
					strings.Contains(strings.ToLower(cat.Name), lq) || strings.Contains(strings.ToLower(pr.Region), lq)) {
					sp.Products = append(sp.Products, pr)
				}
			}
		}
		sp.Docs = searchKB(ctx, q)
		if len(sp.Docs) > 8 {
			sp.Docs = sp.Docs[:8]
		}
		pat := "%" + strings.NewReplacer(`\\`, `\\\\`, `%`, `\\%`, `_`, `\\_`).Replace(q) + "%"
		sp.News = scanArticles(ctx, `SELECT `+articleCols+` FROM site_articles
			WHERE status = 1 AND (title ILIKE $1 OR summary ILIKE $1)
			ORDER BY published_at DESC NULLS LAST, id DESC LIMIT 8`, pat)
	}
	p.Search, p.Title = sp, "搜索"
	if q != "" {
		p.Title = "搜索：" + q
	}
	renderPage(ctx, c, "search", p)
}
