// 官网页面（2.5.0.0 起服务端渲染）：把库里的装修数据拼成 internal/storefront 的
// 视图模型，再交给它出 HTML。
//
// 数据与 /api/v1/site/bootstrap 同源、同一套缓存失效（InvalidateBootstrap）：
// 后台保存任何官网相关的东西，下一个访客看到的就是新内容。
//
// 「没配就不显示」在这里落实：某块配置不存在、为空或格式不对，对应字段就留空，
// 模板整块不输出。绝不在这里补演示内容。

package sitecms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/storefront"
	"Printf/backend_template/internal/webassets"
	"Printf/backend_template/pkg/htmlsan"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// sfSnapshot 一次拼好的全站数据。页面渲染只读它，不再各自查库。
type sfSnapshot struct {
	shell storefront.Shell
	home  *storefront.Home
	// 以下给子页面用
	catalog   []storefront.Category // 产品列表页：全部分类与商品
	actTabs   []actTabView          // 活动页
	actEndsAt int64
	actExtra  actExtra         // 活动页的优惠券与规则
	faqs      []storefront.FAQ // 帮助中心放全部常见问题（首页只放前 5 条）
	about     *storefront.AboutPage
	at        time.Time
}

var (
	sfCache atomic.Pointer[sfSnapshot]
	sfMu    sync.Mutex
)

func invalidateStorefront() { sfCache.Store(nil) }

// storefrontSnapshot 取全站数据：新鲜的缓存直接用；过期了只让一个请求去重建，
// 其余的先用旧值（过期一分钟的首页远好过排队等十几条查询）。
func storefrontSnapshot(ctx context.Context) *sfSnapshot {
	cached := sfCache.Load()
	if cached != nil && time.Since(cached.at) < bootstrapTTL {
		return cached
	}
	if !sfMu.TryLock() {
		if cached != nil {
			return cached
		}
		sfMu.Lock()
	}
	defer sfMu.Unlock()
	if e := sfCache.Load(); e != nil && time.Since(e.at) < bootstrapTTL {
		return e
	}
	snap := buildStorefront(ctx)
	sfCache.Store(snap)
	return snap
}

// blockRaw site_blocks 里的一行（只取官网要用的）。
type blockRaw struct {
	Title, Subtitle, Payload string
}

func fetchBlocksRaw(ctx context.Context, scope string) map[string]blockRaw {
	out := map[string]blockRaw{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT block_key, COALESCE(title,''), COALESCE(subtitle,''), COALESCE(payload::text,'{}')
		FROM site_blocks WHERE status = 1 AND scope = $1 ORDER BY sort ASC, id ASC`, scope)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query blocks failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var b blockRaw
		if rows.Scan(&k, &b.Title, &b.Subtitle, &b.Payload) == nil {
			out[k] = b
		}
	}
	return out
}

// decodeBlock 把某个内容块的 payload 解到 v 里；块不存在或格式不对返回 false（当没配）。
func decodeBlock(ctx context.Context, blocks map[string]blockRaw, key string, v any) bool {
	b, ok := blocks[key]
	if !ok || strings.TrimSpace(b.Payload) == "" {
		return false
	}
	if err := sonic.UnmarshalString(b.Payload, v); err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 内容块 %s 格式不对，按未配置处理: %v", key, err)
		return false
	}
	return true
}

func buildStorefront(ctx context.Context) *sfSnapshot {
	cfg := fetchConfigs(ctx)
	blocks := fetchBlocksRaw(ctx, "home")
	hp := fetchHomeProducts(ctx)
	storeHomeProducts(hp) // 匿名商品接口的白名单缓存跟着一起刷新

	site := sfSite(cfg)
	cats, hot := sfCategories(site, hp)
	sols := sfSolutions(ctx, site)
	arts := sfArticles(ctx, 13)
	actTabs, actEndsAt, actMore := parseActivities(ctx, site, blocks)
	act := sfActivityFromTabs(actTabs, actEndsAt)

	shell := storefront.Shell{
		Site:       site,
		Categories: cats,
		Hot:        hot,
		LegalLinks: sfLegalLinks(cfg["footer.links"]),
	}
	shell.Nav, shell.DocsLink = sfNav(ctx, blocks, len(cats) > 0, act != nil, len(sols) > 0, len(arts) > 0)
	shell.Footer = sfFooter(cats, sols, len(arts) > 0)
	shell.CTA = sfCTA(cats)

	home := &storefront.Home{
		Slides:     sfSlides(ctx, site, cats),
		Perks:      sfPerks(ctx, blocks),
		Activity:   act,
		Categories: cats,
		Solutions:  sols,
		Stats:      sfStats(ctx, blocks),
	}
	home.NewsFeature, home.NewsColumns = sfNews(arts)
	faqs := sfExtras(ctx, blocks, &shell, home)
	// 首屏主视觉上的玻璃小卡：配了机房节点就取前两个（名称 + 线路），没配不显示
	if len(home.Slides) > 0 {
		for i, n := range home.Nodes {
			if i == 2 {
				break
			}
			home.Slides[0].Glass = append(home.Slides[0].Glass, storefront.Link{Title: n.Name, Desc: n.Line})
		}
	}
	return &sfSnapshot{shell: shell, home: home, at: time.Now(),
		catalog: fetchCatalog(ctx, site), actTabs: actTabs, actEndsAt: actEndsAt, actExtra: actMore,
		faqs: faqs, about: sfAbout(ctx, cfg, blocks)}
}

/* ---------- 站点信息 ---------- */

func sfSite(cfg map[string]string) storefront.Site {
	g := func(k string) string { return strings.TrimSpace(cfg[k]) }
	s := storefront.Site{
		Name: g("site.name"), Logo: g("site.logo"), LogoOnly: g("site.logo_only") == "true",
		Slogan: g("site.slogan"), Brand: g("site.brand_color"), Favicon: g("site.favicon"),
		Phone: g("contact.phone"), Email: g("contact.email"), QQ: g("contact.qq"),
		Hours: g("contact.workhours"), Address: g("contact.address"),
		ICP: g("footer.icp"), Police: g("footer.police"), Copyright: g("footer.copyright"),
		CompanyName: g("company.name"),
		SEOTitle:    g("seo.title"), SEOKeywords: g("seo.keywords"), SEODesc: g("seo.description"),
		CatalogURL: "/console/market/catalog", BuyURL: "/console/market/buy/",
	}
	if s.Name == "" {
		s.Name = "紫薇 IDC 业务管理系统"
	}
	// 「客服入口」里填的可以是电话、QQ 或网址；是网址才能当「在线咨询」的链接
	if entry := g("console.service_entry"); strings.HasPrefix(entry, "https://") || strings.HasPrefix(entry, "http://") {
		s.ServiceURL = entry
	}
	// 后台开了「官网选购入口使用商店模板」：选购入口改走 /shop，由它决定去模板还是回控制台
	if g("shop.entry_template") == "true" {
		s.CatalogURL, s.BuyURL = "/shop", "/shop?id="
	}
	return s
}

// sfLegalLinks 页脚链接行。后台 footer.links 是 JSON 数组 [{"name":"隐私政策","url":"/x"}]，写坏了当没配。
func sfLegalLinks(raw string) []storefront.Link {
	var in []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if strings.TrimSpace(raw) == "" || sonic.UnmarshalString(raw, &in) != nil {
		return nil
	}
	var out []storefront.Link
	for _, l := range in {
		if strings.TrimSpace(l.Name) != "" {
			out = append(out, storefront.Link{Title: l.Name, URL: l.URL})
		}
	}
	return out
}

/* ---------- 商品 ---------- */

func sfProduct(site storefront.Site, p homeProductItem) storefront.Product {
	return storefront.Product{
		ID: p.Id, Name: p.Name, Desc: firstLine(p.Desc), Category: p.Category,
		Price: p.Price, Cycle: p.Cycle, URL: site.BuyURL + strconv.FormatInt(p.Id, 10),
		Specs: specLines(p.Desc), Region: regionLine(p.Desc),
	}
}

// descLines 商品简介 → 纯文本行，和规格行从第几行开始。
//
// 简介先过 htmlsan.HTMLToText：上游同步、魔方迁移来的简介原样是 HTML（<li><strong>内存：</strong>4G</li>、
// <h6>…<br>），不转的话卡片上露出尖括号、规格也拆不出来；转出来是纯文字，模板照旧转义显示，没有 XSS 面。
// 第一行本身就是「名称：值」时不当一句话介绍、当规格（老财务的简介没有介绍句，全是规格行）。
func descLines(desc string) (lines []string, specFrom int) {
	text := strings.TrimSpace(htmlsan.HTMLToText(desc))
	if text == "" {
		return nil, 0
	}
	lines = strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if reSpecLine.MatchString(lines[0]) {
		return lines, 0
	}
	return lines, 1
}

// regionLine 商品所在地区：简介里「地区：香港」这样的一行（也认「机房」「区域」）。
// 商品表没有地区字段——同一个商品在不同站点可能按机房、国家或线路来分，交给运营自己写。
func regionLine(desc string) string {
	lines, from := descLines(desc)
	for _, l := range lines[min(from, len(lines)):] {
		if m := reSpecLine.FindStringSubmatch(l); m != nil && isRegionKey(m[1]) {
			return m[2]
		}
	}
	return ""
}

func isRegionKey(k string) bool {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "地区", "机房", "区域", "region":
		return true
	}
	return false
}

// reSpecLine 「CPU：2 核」「带宽: 30 Mbps」「内存|4 GB」这样的一行：名称最多 8 个字，值最多 20 个字。
var reSpecLine = regexp.MustCompile(`^\s*([^:：|\s][^:：|]{0,7}?)\s*[:：|]\s*(\S.{0,19}?)\s*$`)

// specLines 商品卡上的规格格子。真实商品的规格是可选配置项，没有固定的一组值，
// 所以由运营在商品简介里写：第一行是一句话简介，后面每行一个「名称：值」，最多取 4 行。
// 没按这个格式写的商品，卡片上只显示简介和起价。
func specLines(desc string) []string {
	lines, from := descLines(desc)
	var out []string
	for _, l := range lines[min(from, len(lines)):] {
		if m := reSpecLine.FindStringSubmatch(l); m != nil && !isRegionKey(m[1]) { // 地区单独显示成角标
			out = append(out, m[1]+"|"+m[2])
			if len(out) == 4 {
				break
			}
		}
	}
	return out
}

// firstLine 卡片上的一句话介绍：简介第一行，太长截断；第一行就是规格行时没有介绍。
func firstLine(desc string) string {
	lines, from := descLines(desc)
	if len(lines) == 0 || from == 0 {
		return ""
	}
	s := strings.TrimSpace(lines[0])
	if r := []rune(s); len(r) > 60 {
		return string(r[:58]) + "…"
	}
	return s
}

// minPrice 一组商品里最低的起价（只比较大小、原样返回字符串，不做金额运算）。
func minPrice(ps []storefront.Product) (price, cycle string) {
	best := -1.0
	for _, p := range ps {
		v, err := strconv.ParseFloat(p.Price, 64)
		if err != nil || v <= 0 {
			continue
		}
		if best < 0 || v < best {
			best, price, cycle = v, p.Price, p.Cycle
		}
	}
	return
}

func sfCategories(site storefront.Site, hp *homeProducts) (cats []storefront.Category, hot []storefront.Product) {
	if hp == nil {
		return nil, nil
	}
	for _, c := range hp.Categories {
		if len(c.Products) == 0 {
			continue // 空分类不上官网：点进去什么都没有
		}
		cat := storefront.Category{Key: c.Key, Name: c.Name, Icon: c.Icon}
		cat.Tagline, cat.Points = splitTagline(c.Tagline)
		for _, p := range c.Products {
			cat.Products = append(cat.Products, sfProduct(site, p))
		}
		cat.MinPrice, _ = minPrice(cat.Products)
		cats = append(cats, cat)
	}
	if hp.Hot != nil {
		for _, p := range hp.Hot.Products {
			hot = append(hot, sfProduct(site, p))
		}
	}
	if len(hot) == 0 {
		for _, p := range hp.Featured {
			hot = append(hot, sfProduct(site, p))
		}
	}
	if len(hot) > 5 {
		hot = hot[:5]
	}
	return cats, hot
}

/* ---------- 首屏 ---------- */

// 旧版轮播的 theme 是插画键；新官网按它挑一张内置主视觉，认不出的按顺序轮着用。
var slideArt = map[string]string{"shield": "hero-shield", "console": "hero-cloud", "network": "hero-globe", "gift": "hero-promo"}
var slideArtOrder = []string{"hero-cloud", "hero-shield", "hero-globe", "hero-promo"}

func isVideo(u string) bool {
	u = strings.ToLower(u)
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return strings.HasSuffix(u, ".mp4") || strings.HasSuffix(u, ".webm")
}

func sfSlides(ctx context.Context, site storefront.Site, cats []storefront.Category) []storefront.Slide {
	banners := fetchBanners(ctx)
	// 按钮链到某个商品选购页的那一屏，顺带显示该商品的起价
	linked := map[int]int64{}
	var ids []int64
	for i, b := range banners {
		if m := reBuyLink.FindStringSubmatch(strings.TrimSpace(b.BtnLink)); m != nil {
			if id, err := strconv.ParseInt(m[1], 10, 64); err == nil && id > 0 {
				linked[i] = id
				ids = append(ids, id)
			}
		}
	}
	prices := map[int64]homeProductItem{}
	if len(ids) > 0 {
		for _, p := range productsByIDs(ctx, ids) {
			prices[p.Id] = p
		}
	}
	var out []storefront.Slide
	for i, b := range banners {
		if strings.TrimSpace(b.Title) == "" {
			continue
		}
		art := slideArt[b.Theme]
		if art == "" {
			art = slideArtOrder[i%len(slideArtOrder)]
		}
		custom := b.ImageUrl
		if isVideo(custom) {
			custom = "" // 旧版首屏用视频做背景，新版是图片主视觉
		}
		link := b.BtnLink
		if strings.TrimSpace(link) == "" {
			link = site.CatalogURL
		}
		// 描述：第一行是正文，后面每行是一条卖点（最多 4 条，带对勾显示）
		sub, points := splitDescribe(b.Describe)
		sl := storefront.Slide{
			// 底部页签：上面一行是标题的第一行，下面一行是第一条卖点（没有就用角标）
			Tab: shorten(strings.SplitN(strings.ReplaceAll(b.Title, "\\n", "\n"), "\n", 2)[0], 12), TabSub: shorten(firstNonEmpty(first(points), b.Label), 14),
			Chip: b.Label, Title: b.Title, Sub: sub, Points: points,
			BtnText: b.BtnText, BtnLink: link, Image: storefront.Image(custom, art),
		}
		if p, ok := prices[linked[i]]; ok {
			sl.Price, sl.Cycle = p.Price, p.Cycle
			sl.BtnLink = site.BuyURL + strconv.FormatInt(p.Id, 10)
		}
		out = append(out, sl)
	}
	if len(out) > 0 || len(cats) == 0 {
		if len(out) > 5 {
			out = out[:5]
		}
		if len(out) == 0 {
			// 既没轮播也没商品（刚装好的空系统）：只放站名，别的都不编
			out = []storefront.Slide{{Title: site.Name, Sub: site.Slogan, BtnLink: site.CatalogURL, Image: storefront.Image("", "hero-cloud")}}
		}
		return out
	}
	// 没配轮播：用在售的商品分类自动生成一屏
	names := make([]string, 0, 3)
	var all []storefront.Product
	for i, c := range cats {
		if i < 3 {
			names = append(names, c.Name)
		}
		all = append(all, c.Products...)
	}
	price, cycle := minPrice(all)
	return []storefront.Slide{{
		Title: strings.Join(names, "、") + "\n" + firstNonEmpty(site.Slogan, "在线下单，自动开通"),
		Sub:   "选好配置下单，系统自动开通；开通后在控制台里自己管理。",
		Price: price, Cycle: cycle, BtnLink: site.CatalogURL, Image: storefront.Image("", "hero-cloud"),
	}}
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func shorten(s string, n int) string {
	r := []rune(strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")))
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return string(r)
}

// 旧版快捷入口的图标是线条图标键；新官网换成内置的立体图标。
var perkIcon = map[string]string{"gift": "icons-promo-1", "server": "icons-product-1", "doc": "icons-feature-3", "chart": "icons-promo-5", "shield": "icons-product-3", "coupon": "icons-promo-2"}

func sfPerks(ctx context.Context, blocks map[string]blockRaw) []storefront.Perk {
	var in []struct {
		Icon  string `json:"icon"`
		Title string `json:"title"`
		Desc  string `json:"desc"`
		Link  string `json:"link"`
	}
	if !decodeBlock(ctx, blocks, "hero_cards", &in) {
		return nil
	}
	var out []storefront.Perk
	for _, c := range in {
		if strings.TrimSpace(c.Title) == "" {
			continue
		}
		icon := c.Icon
		if v, ok := perkIcon[icon]; ok {
			icon = v
		}
		out = append(out, storefront.Perk{Icon: icon, Title: c.Title, Desc: c.Desc, Link: c.Link})
		if len(out) == 4 {
			break
		}
	}
	return out
}

/* ---------- 活动 ---------- */

// parseEndsAt 认两种写法；解析不了或已经过去返回 0（不显示倒计时）。
func parseEndsAt(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	loc := time.FixedZone("CST", 8*3600)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			if t.After(time.Now()) {
				return t.UnixMilli()
			}
			return 0
		}
	}
	return 0
}

/* ---------- 解决方案 / 数据 / 新闻 ---------- */

// sfSolutions 解决方案。advantages / product_ids 是 2.5.0.0 新增的两列：
// 用 to_jsonb(s)->'列名' 取，库还没迁移（列不存在）时得到 NULL 而不是报错，官网照常能开。
// 配了优势条目就用它；没配则把旧的「能力点」逐条当标题显示。
func sfSolutions(ctx context.Context, site storefront.Site) []storefront.Solution {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT solution_key, name, title, description, COALESCE(points::text,'[]'), COALESCE(image_url,''),
		       COALESCE((to_jsonb(s)->'advantages')::text,'[]'), COALESCE((to_jsonb(s)->'product_ids')::text,'[]'),
		       COALESCE((to_jsonb(s)->'pains')::text,'[]')
		FROM site_solutions s WHERE status = 1 ORDER BY sort ASC, id ASC LIMIT 8`)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query solutions failed: %v", err)
		return nil
	}
	type raw struct {
		sol    storefront.Solution
		pids   []int64
		points []string
		advs   []solutionAdvantage
		pains  []solutionAdvantage
	}
	var list []raw
	var allIDs []int64
	for rows.Next() {
		var r raw
		var pts, advs, pids, pains string
		if rows.Scan(&r.sol.Key, &r.sol.Name, &r.sol.Title, &r.sol.Desc, &pts, &r.sol.Image, &advs, &pids, &pains) != nil {
			continue
		}
		if strings.TrimSpace(r.sol.Key) == "" || strings.TrimSpace(r.sol.Name) == "" {
			continue
		}
		_ = sonic.UnmarshalString(pts, &r.points)
		_ = sonic.UnmarshalString(advs, &r.advs)
		_ = sonic.UnmarshalString(pids, &r.pids)
		_ = sonic.UnmarshalString(pains, &r.pains)
		allIDs = append(allIDs, r.pids...)
		list = append(list, r)
	}
	rows.Close()
	prods := map[int64]homeProductItem{}
	if len(allIDs) > 0 {
		for _, p := range productsByIDs(ctx, allIDs) {
			prods[p.Id] = p
		}
	}
	var out []storefront.Solution
	for _, r := range list {
		sol := r.sol
		sol.Title = firstNonEmpty(sol.Title, sol.Name)
		for _, a := range r.advs {
			if strings.TrimSpace(a.Title) != "" && len(sol.Points) < 6 {
				sol.Points = append(sol.Points, storefront.Point{Title: a.Title, Desc: a.Desc})
			}
		}
		for _, a := range r.pains {
			if strings.TrimSpace(a.Title) != "" && len(sol.Pains) < 3 {
				sol.Pains = append(sol.Pains, storefront.Point{Title: a.Title, Desc: a.Desc})
			}
		}
		if len(sol.Points) == 0 {
			for _, p := range r.points {
				if p = strings.TrimSpace(p); p != "" && len(sol.Points) < 4 {
					sol.Points = append(sol.Points, storefront.Point{Title: p})
				}
			}
		}
		for _, id := range r.pids {
			if p, ok := prods[id]; ok && len(sol.Products) < 3 {
				sol.Products = append(sol.Products, sfProduct(site, p))
			}
		}
		out = append(out, sol)
	}
	return out
}

// solutionAdvantage 解决方案的一条优势（2.5.0.0）。
type solutionAdvantage struct {
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

func sfStats(ctx context.Context, blocks map[string]blockRaw) []storefront.Stat {
	var in []struct {
		Value  string `json:"value"`
		Suffix string `json:"suffix"`
		Unit   string `json:"unit"`
		Label  string `json:"label"`
	}
	if !decodeBlock(ctx, blocks, "stats", &in) {
		return nil
	}
	var out []storefront.Stat
	for _, s := range in {
		if strings.TrimSpace(s.Value) == "" || strings.TrimSpace(s.Label) == "" {
			continue
		}
		out = append(out, storefront.Stat{Value: s.Value, Unit: firstNonEmpty(s.Suffix, s.Unit), Label: s.Label})
		if len(out) == 4 {
			break
		}
	}
	return out
}

func sfArticles(ctx context.Context, limit int) []storefront.Article {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, category, title, COALESCE(summary,''), COALESCE(to_char(published_at,'YYYY-MM-DD'),''),
		       COALESCE(cover_url,''), views
		FROM site_articles WHERE status = 1
		ORDER BY pinned DESC, published_at DESC NULLS LAST, id DESC LIMIT $1`, limit)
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

// sfNews 首页新闻区：最新一篇做大图，其余按分类分成最多两栏、每栏最多 6 条。
func sfNews(arts []storefront.Article) (*storefront.Article, []storefront.NewsColumn) {
	if len(arts) == 0 {
		return nil, nil
	}
	feat := arts[0]
	var cols []storefront.NewsColumn
	idx := map[string]int{}
	for _, a := range arts[1:] {
		name := firstNonEmpty(a.Category, "最新资讯")
		i, ok := idx[name]
		if !ok {
			if len(cols) == 2 {
				continue
			}
			i = len(cols)
			idx[name] = i
			cols = append(cols, storefront.NewsColumn{Name: name})
		}
		if len(cols[i].Articles) < 6 {
			// 列表里只放月-日，年份在详情页
			if len(a.Date) == 10 {
				a.Date = a.Date[5:]
			}
			cols[i].Articles = append(cols[i].Articles, a)
		}
	}
	return &feat, cols
}

/* ---------- 导航 / 页脚 / 注册横条 ---------- */

// sfNav 顶栏导航。后台「顶部导航」配了就按配的来；没配就按「哪些栏目有内容」自动生成。
func sfNav(ctx context.Context, blocks map[string]blockRaw, hasProducts, hasActivity, hasSolutions, hasNews bool) ([]storefront.NavItem, *storefront.Link) {
	var docs *storefront.Link
	if b, ok := blocks["nav"]; ok {
		if n := webassets.ParseNav(b.Payload); n != nil {
			var out []storefront.NavItem
			for _, it := range n.Items {
				if it.Hidden || strings.TrimSpace(it.Label) == "" {
					continue
				}
				item := storefront.NavItem{Label: it.Label, Link: it.Link, Badge: it.Badge, Blank: it.NewWindow}
				switch it.Menu {
				case webassets.NavMenuProducts:
					if !hasProducts {
						continue
					}
					item.Mega, item.Link = true, "/products.html"
				case webassets.NavMenuActivities:
					item.Link = "/act/"
				case webassets.NavMenuGroups:
					item.Link = firstNonEmpty(it.AllLink, "#")
					for _, g := range it.Groups {
						ng := storefront.NavGroup{Title: g.Title}
						for _, l := range g.Links {
							if strings.TrimSpace(l.Title) != "" {
								ng.Links = append(ng.Links, storefront.Link{Title: l.Title, Desc: l.Desc, URL: l.Link})
							}
						}
						if len(ng.Links) > 0 {
							item.Groups = append(item.Groups, ng)
						}
					}
				}
				out = append(out, item)
			}
			if strings.TrimSpace(n.Docs.Label) != "" {
				docs = &storefront.Link{Title: n.Docs.Label, URL: n.Docs.Link}
			}
			if len(out) > 0 {
				return out, docs
			}
		}
	}
	var out []storefront.NavItem
	if hasActivity {
		out = append(out, storefront.NavItem{Label: "最新活动", Link: "/act/", Badge: "HOT"})
	}
	if hasProducts {
		out = append(out, storefront.NavItem{Label: "产品与服务", Link: "/products.html", Mega: true})
	}
	if hasSolutions {
		out = append(out, storefront.NavItem{Label: "解决方案", Link: "/#solutions"})
	}
	if hasNews {
		out = append(out, storefront.NavItem{Label: "新闻公告", Link: "/news.html"})
	}
	out = append(out, storefront.NavItem{Label: "帮助中心", Link: "/help/"}, storefront.NavItem{Label: "关于我们", Link: "/about.html"})
	return out, nil
}

// sfFooter 页脚分栏：按实际有的内容自动生成（后台自定义分栏在后续提交加）。
func sfFooter(cats []storefront.Category, sols []storefront.Solution, hasNews bool) []storefront.FooterColumn {
	var out []storefront.FooterColumn
	if len(cats) > 0 {
		col := storefront.FooterColumn{Title: "产品"}
		for i, c := range cats {
			if i == 5 {
				break
			}
			col.Links = append(col.Links, storefront.Link{Title: c.Name, URL: "/products.html?cat=" + c.Key})
		}
		out = append(out, col)
	}
	if len(sols) > 0 {
		col := storefront.FooterColumn{Title: "解决方案"}
		for i, s := range sols {
			if i == 5 {
				break
			}
			col.Links = append(col.Links, storefront.Link{Title: s.Name, URL: "/solution/" + s.Key + ".html"})
		}
		out = append(out, col)
	}
	sup := storefront.FooterColumn{Title: "支持与服务", Links: []storefront.Link{
		{Title: "帮助中心", URL: "/help/"},
		{Title: "提交工单", URL: "/console/support/tickets"},
		{Title: "控制台", URL: "/console/"},
	}}
	if hasNews {
		sup.Links = append(sup.Links, storefront.Link{Title: "新闻公告", URL: "/news.html"})
	}
	return append(out, sup)
}

func sfCTA(cats []storefront.Category) storefront.CTA {
	cta := storefront.CTA{Title: "现在注册，开通你的第一个服务", AuthedTitle: "欢迎回来，进入控制台管理你的服务"}
	var names []string
	var all []storefront.Product
	for i, c := range cats {
		if i < 3 {
			names = append(names, c.Name)
		}
		all = append(all, c.Products...)
	}
	if len(names) > 0 {
		cta.Sub = strings.Join(names, "、")
		if p, cyc := minPrice(all); p != "" {
			cta.Sub += "，最低 ¥" + p
			if cyc != "" {
				cta.Sub += "/" + cyc
			}
			cta.Sub += "起"
		}
	}
	return cta
}

/* ---------- 页面处理器 ---------- */

// writePage 输出一个渲染好的页面：协商缓存（内容没变回 304）+ 页面用的安全头。
func writePage(c *app.RequestContext, html []byte) {
	sum := sha256.Sum256(html)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	webassets.PageHeaders(c)
	// 页面本身不让浏览器强缓存：后台改了内容，访客刷新就该看到
	c.Response.Header.Set("Cache-Control", "no-cache")
	c.Response.Header.Set("ETag", etag)
	if string(c.Request.Header.Peek("If-None-Match")) == etag {
		c.SetStatusCode(consts.StatusNotModified)
		return
	}
	c.Response.Header.SetContentType("text/html; charset=utf-8")
	c.SetStatusCode(consts.StatusOK)
	c.Response.SetBodyRaw(html)
}

func pageUnavailable(c *app.RequestContext) {
	c.Response.Header.Set("Cache-Control", "no-store")
	c.Response.Header.SetContentType("text/plain; charset=utf-8")
	c.SetStatusCode(consts.StatusServiceUnavailable)
	c.Response.SetBodyString("站点暂时无法访问，请稍后再试")
}

// PageHome GET /
func PageHome(ctx context.Context, c *app.RequestContext) {
	if globals.DB == nil || globals.DB.Pool == nil {
		pageUnavailable(c)
		return
	}
	snap := storefrontSnapshot(ctx)
	page := &storefront.Page{Shell: snap.shell, Home: snap.home}
	page.Page, page.Canonical = "home", "/"
	if snap.home.Activity != nil {
		page.CTA.Gift = true
	}
	html, err := storefront.Render("home", page)
	if err != nil {
		hlog.CtxErrorf(ctx, "storefront: 首页渲染失败: %v", err)
		pageUnavailable(c)
		return
	}
	writePage(c, html)
}

// splitTagline 分类标语：第一行是介绍，后面的行（最多 3 行）是介绍卡上的要点。
func splitTagline(t string) (tagline string, points []string) {
	for i, l := range strings.Split(strings.ReplaceAll(t, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		} else if i == 0 || tagline == "" {
			tagline = l
		} else if len(points) < 3 {
			points = append(points, l)
		}
	}
	return
}

// reBuyLink 指向某个商品选购页的站内链接：/console/market/buy/12 或 /shop?id=12。
var reBuyLink = regexp.MustCompile(`^(?:/console/market/buy/|/shop\?id=)(\d+)(?:[?#&].*)?$`)

// splitDescribe 轮播描述：第一行是正文，其后的非空行（最多 4 行）是卖点。
func splitDescribe(d string) (sub string, points []string) {
	for _, l := range strings.Split(strings.ReplaceAll(d, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		} else if sub == "" {
			sub = l
		} else if len(points) < 4 {
			points = append(points, l)
		}
	}
	return
}

func first(a []string) string {
	if len(a) > 0 {
		return a[0]
	}
	return ""
}
