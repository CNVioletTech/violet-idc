// 官网商品投影：把计费域的真实商品投到官网（顶部「产品」菜单、云服务能力区、核心产品区）。
//
// 两种来源：
//
//   - **后台配了白名单**（site_blocks 里 block_key='home_products'）：按白名单展示，
//     运营显式勾了哪些分类/商品就是哪些。
//   - **没配分类**：自动取「已启用、且子树里有已上架商品」的一级分类，按 sort_order
//     升序最多 6 个（Auto=true）。2.3.0 之前这里返回 nil、官网回退到模板示例 ——
//     结果真实访客看到的是「香港高防弹性云」「主题云 2023 年中秋放假公告」这种演示内容，
//     比展示真实目录更像事故。自动取只看**已启用分类 + 已上架商品**，后台把测试分类
//     停用/把测试商品下架就不会出现在官网上。
//
// 分类是两级的（product_categories.parent_id）：选中的一级分类连同它的二级分类一起
// 展示，商品既可以挂在一级上也可以挂在二级上。顶部「产品」菜单右侧按二级分类分组，
// 挂在一级分类自己名下的商品单独一组、标题用一级分类名、排在最前；没有二级分类的
// 一级分类只有一组。更深的层级（历史数据）归到它所在的二级分类那一组。
//
// 白名单 payload（三块独立配置，对应官网三个位置）：
//
//	{
//	  "limit": 4,                           // 自动取商品时每组最多几个
//	  "categories": [                       // 云服务能力区的分类 tab + 顶部「产品」菜单
//	    {"id": 166, "name": "云服务器", "tagline": "弹性可扩展", "products": [140, 141]}
//	  ],
//	  "hot": {                              // 云服务能力区 + 顶部「产品」菜单的「热门推荐」
//	    "products": [140, 205, 301],
//	    "feature": {"label": "推荐上云", "title": "...", "description": "...",
//	                "tags": ["a","b","c"], "metrics": [["29 元/月","新用户起"],["60 秒","资源交付"]]}
//	  },
//	  "featured": [140, 205, 301, 302]      // 首页「核心产品」区，最多 4 个
//	}
//
// 每个商品带「起价」——云服务能力区的卡片要显示 "￥30.45 起 / 月"。口径和控制台目录、
// 选购页默认合计一致（pricing_service.EntryPrices：基础价 + 各计价项最便宜一档 + 必选附加项）；
// 没有带周期的方案时退回最低 base_price。没有计价方案的商品起价为空，前端不显示价格。

package sitecms

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

type homeProductItem struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
	Desc string `json:"desc"`
	// Price 起价，已格式化（如 "30.45"）；无计价方案时为空
	Price string `json:"price"`
	// Cycle 起价对应的计费周期（如 "月"）；无则为空
	Cycle string `json:"cycle"`
	// Category 所属分类名，热门/核心产品这类跨分类的列表里要显示
	Category string `json:"category"`
	// CategoryId 只在服务端分组用，不下发
	CategoryId int64 `json:"-"`
}

// homeProductGroup 顶部「产品」菜单右侧的一组商品（一个二级分类）。
type homeProductGroup struct {
	Key      string            `json:"key"`
	Name     string            `json:"name"`
	Products []homeProductItem `json:"products"`
}

type homeProductCategory struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Icon    string `json:"icon"`
	Tagline string `json:"tagline"`
	// Products 该分类（含二级分类）展示的全部商品，按分组顺序摊平；云服务能力区的 tab 用它
	Products []homeProductItem `json:"products"`
	// Groups 顶部「产品」菜单右侧的分组，规则见文件头注释
	Groups []homeProductGroup `json:"groups"`
}

// homeHotFeature 热门推荐大卡的文案。全部可选，空字段前端保留模板原文。
type homeHotFeature struct {
	Label       string      `json:"label"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Tags        []string    `json:"tags"`
	Metrics     [][2]string `json:"metrics"`
}

type homeHot struct {
	Feature  homeHotFeature    `json:"feature"`
	Products []homeProductItem `json:"products"`
}

// homeProducts bootstrap 里 products 字段的完整形状。
type homeProducts struct {
	Categories []homeProductCategory `json:"categories"`
	Hot        *homeHot              `json:"hot"`
	Featured   []homeProductItem     `json:"featured"`
	// Latest 顶部「产品」菜单的「最新产品」：展示中的分类（含二级）里最新上架的几个。
	// 只在展示中的分类里挑：全库最新的往往是刚建的测试商品
	Latest []homeProductItem `json:"latest"`
	// Auto 分类没在后台配，是按已启用的一级分类自动取的
	Auto bool `json:"auto"`
}

type homeProductsWhitelist struct {
	Limit      int `json:"limit"`
	Categories []struct {
		Id       int64   `json:"id"`
		Name     string  `json:"name"`
		Icon     string  `json:"icon"`
		Tagline  string  `json:"tagline"`
		Products []int64 `json:"products"`
	} `json:"categories"`
	Hot *struct {
		Products []int64        `json:"products"`
		Feature  homeHotFeature `json:"feature"`
	} `json:"hot"`
	Featured []int64 `json:"featured"`
}

const (
	// autoCategoryLimit 没配分类时自动取的一级分类个数（顶部菜单左侧 tab 的位置有限）
	autoCategoryLimit = 6
	// latestLimit 「最新产品」个数（菜单侧栏两列两行）
	latestLimit = 4
)

// catNode 分类树上的一个节点（只取官网要用的字段）。
type catNode struct {
	Id   int64
	Name string
	Code string
	Icon string
}

// homeCategoryPick 要展示的一个分类：后台白名单里的一条，或自动取的一级分类（覆盖字段全空）。
type homeCategoryPick struct {
	Id       int64
	Name     string
	Icon     string
	Tagline  string
	Products []int64
}

// fetchHomeProducts 取官网展示的商品。数据库不可用时返回 nil；
// 其余情况总返回非 nil（哪怕一个商品都没有）—— 前端据此清掉模板里的演示商品。
func fetchHomeProducts(ctx context.Context) *homeProducts {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	var wl homeProductsWhitelist
	var payload string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(payload::text,'{}') FROM site_blocks
		 WHERE block_key = 'home_products' AND status = 1`).Scan(&payload); err == nil {
		if err := sonic.UnmarshalString(payload, &wl); err != nil {
			hlog.CtxWarnf(ctx, "sitecms: 官网商品配置解析失败，按未配置处理: %v", err)
			wl = homeProductsWhitelist{}
		}
	}
	limit := wl.Limit
	if limit <= 0 || limit > 12 {
		limit = 4
	}

	out := &homeProducts{Categories: []homeProductCategory{}, Featured: []homeProductItem{}, Latest: []homeProductItem{}}

	picks := make([]homeCategoryPick, 0, len(wl.Categories))
	for _, c := range wl.Categories {
		if c.Id > 0 {
			picks = append(picks, homeCategoryPick{Id: c.Id, Name: c.Name, Icon: c.Icon, Tagline: c.Tagline, Products: c.Products})
		}
	}
	if len(picks) == 0 {
		out.Auto = true
		for _, id := range autoCategoryIDs(ctx, autoCategoryLimit) {
			picks = append(picks, homeCategoryPick{Id: id})
		}
	}

	var shown []int64 // 展示中的分类（含子树），「最新产品」在这里面挑
	for _, pk := range picks {
		root, children, groupOf, ok := loadCategorySubtree(ctx, pk.Id)
		if !ok {
			continue
		}
		cat := homeProductCategory{Key: root.Code, Name: root.Name, Icon: root.Icon, Tagline: pk.Tagline}
		if pk.Name != "" {
			cat.Name = pk.Name
		}
		if pk.Icon != "" {
			cat.Icon = pk.Icon
		}
		ids := make([]int64, 0, len(groupOf))
		for id := range groupOf {
			ids = append(ids, id)
		}
		var items []homeProductItem
		perGroup := limit
		if len(pk.Products) > 0 {
			// 运营显式勾了哪几个就展示哪几个，不受 limit 约束
			items, perGroup = productsByIDs(ctx, pk.Products), 0
		} else {
			items = productsInCategories(ctx, ids)
		}
		cat.Groups = groupProducts(root, cat.Name, children, groupOf, items, perGroup)
		cat.Products = flattenGroups(cat.Groups)
		out.Categories = append(out.Categories, cat)
		shown = append(shown, ids...)
	}

	if wl.Hot != nil && len(wl.Hot.Products) > 0 {
		out.Hot = &homeHot{Feature: wl.Hot.Feature, Products: productsByIDs(ctx, wl.Hot.Products)}
	}
	if len(wl.Featured) > 0 {
		// 首页核心产品区只有四张卡的位置
		ids := wl.Featured
		if len(ids) > 4 {
			ids = ids[:4]
		}
		out.Featured = productsByIDs(ctx, ids)
	}
	if len(shown) > 0 {
		out.Latest = latestProducts(ctx, shown, latestLimit)
	}
	return out
}

/* ---------- 商品投影缓存（给匿名的商品详情/试算白名单判断用） ---------- */

// 官网商品详情、试算、按 id 取商品这几个匿名接口每次都要判断「这个商品在不在官网上」，
// 而一次 fetchHomeProducts 是十几条查询（每个分类查子树 + 商品）。匿名接口不能这么放大，
// 跟 bootstrap 共用失效时机（InvalidateBootstrap）和 TTL。
type homeProductsEntry struct {
	v  *homeProducts
	at time.Time
}

var homeProductsCache atomic.Pointer[homeProductsEntry]

func storeHomeProducts(v *homeProducts) {
	homeProductsCache.Store(&homeProductsEntry{v: v, at: time.Now()})
}

func cachedHomeProducts(ctx context.Context) *homeProducts {
	if e := homeProductsCache.Load(); e != nil && time.Since(e.at) < bootstrapTTL {
		return e.v
	}
	v := fetchHomeProducts(ctx)
	storeHomeProducts(v)
	return v
}

/* ---------- 分类树 ---------- */

// categorySubtreeSQL 某分类下全部已启用的后代分类，每个带上它归属的二级分类（top_id）。
// 深度封顶防环（parent_id 写成环的脏数据不至于把查询跑死）。
const categorySubtreeSQL = `
	WITH RECURSIVE sub AS (
		SELECT id, id AS top_id, 1 AS depth FROM product_categories
		 WHERE parent_id = $1 AND status = 1 AND deleted_at IS NULL
		UNION ALL
		SELECT c.id, sub.top_id, sub.depth + 1 FROM product_categories c
		  JOIN sub ON c.parent_id = sub.id
		 WHERE c.status = 1 AND c.deleted_at IS NULL AND sub.depth < 4
	)
	SELECT sub.id, sub.top_id, sub.depth, c.name, c.code, COALESCE(c.icon,'')
	FROM sub JOIN product_categories c ON c.id = sub.id
	ORDER BY sub.depth ASC, c.sort_order ASC, c.id ASC`

// loadCategorySubtree 取一个分类和它的二级分类。groupOf 把子树里每个分类映射到
// 它所属的分组：分类自己 → 自己，二级及更深 → 所在的二级分类。
// 分类不存在 / 买家看不见（已停用，或某一级上级停用，见 repo.BuyerVisibleProductCond）时 ok=false（官网同步不展示）。
func loadCategorySubtree(ctx context.Context, id int64) (root catNode, children []catNode, groupOf map[int64]int64, ok bool) {
	var visible bool
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id, name, code, COALESCE(icon,''), `+repo.BuyerVisibleProductCond("id")+`
		 FROM product_categories WHERE id = $1 AND deleted_at IS NULL`, id).
		Scan(&root.Id, &root.Name, &root.Code, &root.Icon, &visible); err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 官网商品分类 %d 不存在，已跳过", id)
		return root, nil, nil, false
	}
	if !visible {
		return root, nil, nil, false
	}
	groupOf = map[int64]int64{root.Id: root.Id}
	rows, err := globals.DB.Pool.Query(ctx, categorySubtreeSQL, id)
	if err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 查询分类 %d 的子分类失败: %v", id, err)
		return root, nil, groupOf, true
	}
	defer rows.Close()
	for rows.Next() {
		var (
			c     catNode
			top   int64
			depth int
		)
		if rows.Scan(&c.Id, &top, &depth, &c.Name, &c.Code, &c.Icon) != nil {
			continue
		}
		if _, dup := groupOf[c.Id]; dup { // 环 / 重复路径：先到先得，也挡住绕回自己
			continue
		}
		groupOf[c.Id] = top
		if depth == 1 {
			children = append(children, c)
		}
	}
	return root, children, groupOf, true
}

// autoCategoryIDs 没配分类时自动展示的一级分类：已启用、子树里有已上架商品，按 sort_order 升序。
func autoCategoryIDs(ctx context.Context, limit int) []int64 {
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH RECURSIVE tree AS (
			SELECT id, id AS root_id, 0 AS depth FROM product_categories
			 WHERE (parent_id IS NULL OR parent_id = 0) AND status = 1 AND deleted_at IS NULL
			UNION ALL
			SELECT c.id, tree.root_id, tree.depth + 1 FROM product_categories c
			  JOIN tree ON c.parent_id = tree.id
			 WHERE c.status = 1 AND c.deleted_at IS NULL AND tree.depth < 4
		)
		SELECT r.id FROM product_categories r
		WHERE r.id IN (SELECT tree.root_id FROM tree JOIN products p ON p.category_id = tree.id
		               WHERE p.status = 1 AND p.deleted_at IS NULL)
		ORDER BY r.sort_order ASC, r.id ASC LIMIT $1`, limit)
	if err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 自动取官网商品分类失败: %v", err)
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// groupProducts 把一个一级分类下要展示的商品分组（纯函数，便于单测）。
//
//   - 没有二级分类：一组，标题 = 分类展示名
//   - 有二级分类：挂在一级自己名下的商品一组（标题 = 一级分类展示名，排最前），
//     之后每个有商品的二级分类一组，按分类排序
//   - 显式勾选的商品不在这棵树里（分类后来被挪走了）：算在一级分类自己名下
//
// perGroup>0 时每组最多保留这么多个；运营显式勾选时传 0 不截断。
func groupProducts(root catNode, displayName string, children []catNode, groupOf map[int64]int64, items []homeProductItem, perGroup int) []homeProductGroup {
	out := []homeProductGroup{}
	if len(items) == 0 {
		return out
	}
	if len(children) == 0 {
		return append(out, homeProductGroup{Key: root.Code, Name: displayName, Products: capItems(items, perGroup)})
	}
	byGroup := map[int64][]homeProductItem{}
	for _, p := range items {
		g, ok := groupOf[p.CategoryId]
		if !ok {
			g = root.Id
		}
		byGroup[g] = append(byGroup[g], p)
	}
	if ps := byGroup[root.Id]; len(ps) > 0 {
		out = append(out, homeProductGroup{Key: root.Code, Name: displayName, Products: capItems(ps, perGroup)})
	}
	for _, c := range children {
		if ps := byGroup[c.Id]; len(ps) > 0 {
			out = append(out, homeProductGroup{Key: c.Code, Name: c.Name, Products: capItems(ps, perGroup)})
		}
	}
	return out
}

func capItems(items []homeProductItem, n int) []homeProductItem {
	if n > 0 && len(items) > n {
		return items[:n]
	}
	return items
}

func flattenGroups(groups []homeProductGroup) []homeProductItem {
	out := []homeProductItem{}
	for _, g := range groups {
		out = append(out, g.Products...)
	}
	return out
}

// 商品投影 SQL。这里先取最低的 base_price 兜底，scanProducts 再按 EntryPrices 覆盖成真正的起价。
// LEFT JOIN：没有计价方案的商品也要能上官网（展示类商品、咨询类服务）。
// 下面三个取商品的地方都带 buyerVisible：所在分类被删 / 停用 / 上级停用的商品不上官网（2.6.0.0 跟进 #14，
// 运营在热门推荐 / 核心产品里按编号勾过的也一样——客户点进去也买不了）。
const productSelect = `
	SELECT p.id, p.name, COALESCE(p.description,''), COALESCE(c.name,''),
	       COALESCE((SELECT MIN(pp.base_price)::text FROM pricing_plans pp
	                 WHERE pp.product_id = p.id AND pp.status = 1 AND pp.deleted_at IS NULL), ''),
	       COALESCE((SELECT pp.billing_cycle FROM pricing_plans pp
	                 WHERE pp.product_id = p.id AND pp.status = 1 AND pp.deleted_at IS NULL
	                 ORDER BY pp.base_price ASC LIMIT 1), ''),
	       p.category_id
	FROM products p
	LEFT JOIN product_categories c ON c.id = p.category_id`

// buyerVisible 商品所在分类买家看得见（口径同控制台目录、下单拦截）。
var buyerVisible = repo.BuyerVisibleProductCond("p.category_id")

func scanProducts(ctx context.Context, rows pgx.Rows) []homeProductItem {
	out := []homeProductItem{}
	for rows.Next() {
		var p homeProductItem
		var price, cycle string
		if rows.Scan(&p.Id, &p.Name, &p.Desc, &p.Category, &price, &cycle, &p.CategoryId) == nil {
			p.Price = trimPrice(price)
			p.Cycle = cycleLabel(cycle)
			out = append(out, p)
		}
	}
	rows.Close()
	applyEntryPrices(ctx, out)
	return out
}

// applyEntryPrices 起价换成和选购页默认合计同一口径的整机最低价（以前只取 base_price：
// 基础价 360、必选的独立 IP +40，官网卡片写 ¥360 起，选购页默认 400）。
func applyEntryPrices(ctx context.Context, items []homeProductItem) {
	if len(items) == 0 {
		return
	}
	ids := make([]int64, len(items))
	for i := range items {
		ids[i] = items[i].Id
	}
	entry := pricing_service.EntryPrices(ctx, ids)
	for i := range items {
		if e, ok := entry[items[i].Id]; ok {
			items[i].Price, items[i].Cycle = trimPrice(e.Price), cycleLabel(e.Cycle)
		}
	}
}

// productsByIDs 按给定顺序取商品（运营勾选的顺序就是展示顺序）。
func productsByIDs(ctx context.Context, ids []int64) []homeProductItem {
	rows, err := globals.DB.Pool.Query(ctx, productSelect+`
		WHERE p.id = ANY($1) AND p.status = 1 AND p.deleted_at IS NULL AND `+buyerVisible+`
		ORDER BY array_position($1, p.id)`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 查询官网商品失败: %v", err)
		return []homeProductItem{}
	}
	return scanProducts(ctx, rows)
}

// productsInCategories 一组分类下全部已上架商品，按商品排序。分组与每组截断在 groupProducts 里做。
func productsInCategories(ctx context.Context, catIDs []int64) []homeProductItem {
	rows, err := globals.DB.Pool.Query(ctx, productSelect+`
		WHERE p.category_id = ANY($1) AND p.status = 1 AND p.deleted_at IS NULL AND `+buyerVisible+`
		ORDER BY p.sort_order ASC, p.id ASC LIMIT 500`, catIDs)
	if err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 查询分类商品失败: %v", err)
		return []homeProductItem{}
	}
	return scanProducts(ctx, rows)
}

// latestProducts 一组分类下最新上架（按创建时间）的几个商品。
func latestProducts(ctx context.Context, catIDs []int64, n int) []homeProductItem {
	rows, err := globals.DB.Pool.Query(ctx, productSelect+`
		WHERE p.category_id = ANY($1) AND p.status = 1 AND p.deleted_at IS NULL AND `+buyerVisible+`
		ORDER BY p.created_at DESC, p.id DESC LIMIT $2`, catIDs, n)
	if err != nil {
		hlog.CtxWarnf(ctx, "sitecms: 查询最新商品失败: %v", err)
		return []homeProductItem{}
	}
	return scanProducts(ctx, rows)
}

// trimPrice "30.450000" → "30.45"，"100.00" → "100"。
// numeric 列转 text 会带满精度的零，直接显示很难看。
func trimPrice(s string) string {
	if s == "" {
		return ""
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if _, err := strconv.ParseFloat(s, 64); err != nil {
		return ""
	}
	return s
}

// cycleLabel 把 billing_cycle 的存储值转成官网上的单位字。
// 规范值与 pricing_service.billingCycleIntToStr 一致；另兼容几个历史写法。
func cycleLabel(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "monthly", "month", "月":
		return "月"
	case "quarterly", "quarter", "季":
		return "季"
	case "semi_annually", "半年":
		return "半年"
	case "annually", "yearly", "annual", "year", "年":
		return "年"
	case "biennially":
		return "两年"
	case "triennially":
		return "三年"
	case "hourly", "hour", "小时":
		return "小时"
	case "daily", "day", "日":
		return "日"
	case "once", "onetime", "one_time", "一次性":
		return "一次性"
	case "":
		return ""
	}
	return c
}

// PublicProductsByIDs GET /api/v1/site/products?ids=1,2,3 —— 按 ID 顺序返回商品投影（起价/周期/简介）。
// 官网活动页按后台配置的商品列表渲染卡片用；只回上架商品，最多 24 个。
func PublicProductsByIDs(ctx context.Context, c *app.RequestContext) {
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	// 与 :id 详情一样只对官网配置里的商品生效：这是匿名接口，不过白名单的话
	// 任何人都能按 id 枚举整个目录（含内部/测试商品）。
	allowed := whitelistedProductIDs(ctx)
	var ids []int64
	for _, part := range strings.Split(string(c.Query("ids")), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 && allowed[id] {
			ids = append(ids, id)
		}
		if len(ids) >= 24 {
			break
		}
	}
	if len(ids) == 0 {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []homeProductItem{}})
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": productsByIDs(ctx, ids)})
}
