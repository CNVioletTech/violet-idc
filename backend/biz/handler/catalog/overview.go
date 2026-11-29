// Package catalog 用户端商品目录页的聚合接口。
//
// 目录页一屏要的东西——分类列表（带商品数）、每个商品的起价/周期/分类名/是否热门——
// 分散在 products / product_categories / pricing_plans / site_blocks 四张表里，
// 老的 /api/v1/products 只给商品主表字段（分类名都是空的，更没有价格），
// 前端拼不出像样的卡片。这里一次查齐，前端只管渲染。
//
// 只返回**能买**的商品：上架 + 至少一个启用且带计费周期的计价方案。没有计价方案
// （或方案没填周期）的商品点进去也下不了单，摆出来只会制造报错。
//
// 分类最多两级：返回扁平列表（一级后面紧跟它的子分类），带 parent_id 由前端组树；
// count 是子树口径（自身 + 子分类的可售商品），组装规则见 product_service.BuildCategoryNav。
package catalog

import (
	"Printf/backend_template/pkg/money"
	"context"
	"github.com/shopspring/decimal"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// category 目录页的分类：id/parent_id/name/code/icon/badge/description/count 来自
// product_service.NavCategory，tagline 是官网「商品展示」里给分类配的标语
// （配了就压过 description 当副标题，前端处理）。
type category struct {
	product_service.NavCategory
	Tagline string `json:"tagline"`
}

type item struct {
	Id           int64  `json:"id"`
	Name         string `json:"name"`
	Code         string `json:"code"`
	Desc         string `json:"desc"`
	CategoryId   int64  `json:"category_id"`
	CategoryName string `json:"category_name"`
	Cover        string `json:"cover"`
	Price        string `json:"price"` // 起价，已去尾零；无则空
	Cycle        string `json:"cycle"` // 起价对应周期的中文单位
	Hot          bool   `json:"hot"`   // 后台「官网商品 → 热门推荐」里勾选的
}

type overview struct {
	Categories []category `json:"categories"`
	Products   []item     `json:"products"`
}

// Overview GET /api/v1/catalog/overview
func Overview(ctx context.Context, c *app.RequestContext) {
	out, errCode := buildOverview(ctx)
	if errCode != 0 {
		utils.Error(ctx, c, errCode)
		return
	}
	utils.Ok(ctx, c, code.Success, out)
}

// buildOverview 组装目录页数据；第二个返回值非 0 时是要回给前端的错误码。
func buildOverview(ctx context.Context) (*overview, int) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, code.SystemError
	}
	out := &overview{Categories: []category{}, Products: []item{}}

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT p.id, p.name, p.code, COALESCE(p.description,''), COALESCE(p.category_id,0),
		       COALESCE(c.name,''), COALESCE(p.cover_image,''),
		       COALESCE((SELECT MIN(pp.base_price)::text FROM pricing_plans pp
		                 WHERE pp.product_id = p.id AND pp.status = 1 AND pp.deleted_at IS NULL), ''),
		       COALESCE((SELECT pp.billing_cycle FROM pricing_plans pp
		                 WHERE pp.product_id = p.id AND pp.status = 1 AND pp.deleted_at IS NULL
		                 ORDER BY pp.base_price ASC LIMIT 1), '')
		FROM products p
		LEFT JOIN product_categories c ON c.id = p.category_id AND c.deleted_at IS NULL
		WHERE p.status = 1 AND p.deleted_at IS NULL
		  AND EXISTS (SELECT 1 FROM pricing_plans pp
		              WHERE pp.product_id = p.id AND pp.status = 1 AND pp.deleted_at IS NULL
		                AND COALESCE(pp.billing_cycle,'') <> '')
		ORDER BY p.sort_order ASC, p.id ASC`)
	if err != nil {
		hlog.CtxErrorf(ctx, "catalog overview: 查询商品失败: %v", err)
		return nil, code.SystemError
	}
	hot := hotProductIDs(ctx)
	catCount := map[int64]int{}
	var ids []int64
	for rows.Next() {
		var it item
		var price, cycle string
		if rows.Scan(&it.Id, &it.Name, &it.Code, &it.Desc, &it.CategoryId, &it.CategoryName, &it.Cover, &price, &cycle) != nil {
			continue
		}
		it.Price = trimPrice(price)
		it.Cycle = cycleLabel(cycle)
		it.Hot = hot[it.Id]
		ids = append(ids, it.Id)
		catCount[it.CategoryId]++
		out.Products = append(out.Products, it)
	}
	// 游标中途出错（连接断开、语句超时）时 rows.Next 只是返回 false。
	// 不查 rows.Err，目录页就会安静地少掉一半商品——用户看到的是"这个
	// 型号下架了"，而我们这边没有任何异常。
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		hlog.CtxErrorf(ctx, "catalog overview: 读取商品失败: %v", rowsErr)
		return nil, code.DBQueryFailed
	}
	// 起价 = 基础价 + 每个计价项的最低档：跟随上游的商品基础价是 0、钱全在档位里，
	// 只看 base_price 目录上就是「$0 起」。
	if entry := entryPrices(ctx, ids); len(entry) > 0 {
		for i := range out.Products {
			if e, ok := entry[out.Products[i].Id]; ok {
				out.Products[i].Price = trimPrice(e.price)
				out.Products[i].Cycle = cycleLabel(e.cycle)
			}
		}
	}

	taglines := categoryTaglines(ctx)
	catRows, err := product_service.LoadNavCategoryRows(ctx)
	if err != nil {
		// 分类查不出来 = 目录页没有筛选器，商品全堆在一起。这不是"少个装饰"，
		// 是页面坏了，得让前端知道。
		hlog.CtxErrorf(ctx, "catalog overview: 查询分类失败: %v", err)
		return nil, code.DBQueryFailed
	}
	// 子树里没有可售商品的分类不展示：目录页的分类是筛选器，点开是空的就是噪音
	for _, nc := range product_service.BuildCategoryNav(catRows, catCount) {
		out.Categories = append(out.Categories, category{NavCategory: nc, Tagline: taglines[nc.Id]})
	}
	return out, 0
}

// 官网商品白名单（site_blocks.home_products）里的热门商品与分类 tagline。
// 与 sitecms 共用同一份配置，后台改一处，官网和控制台目录一起变。
type homeProductsPayload struct {
	Categories []struct {
		Id      int64  `json:"id"`
		Tagline string `json:"tagline"`
	} `json:"categories"`
	Hot *struct {
		Products []int64 `json:"products"`
	} `json:"hot"`
}

func loadHomeProducts(ctx context.Context) *homeProductsPayload {
	var payload string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(payload::text,'{}') FROM site_blocks WHERE block_key = 'home_products' AND status = 1`).
		Scan(&payload); err != nil {
		return nil
	}
	var wl homeProductsPayload
	if sonic.UnmarshalString(payload, &wl) != nil {
		return nil
	}
	return &wl
}

func hotProductIDs(ctx context.Context) map[int64]bool {
	out := map[int64]bool{}
	if wl := loadHomeProducts(ctx); wl != nil && wl.Hot != nil {
		for _, id := range wl.Hot.Products {
			out[id] = true
		}
	}
	return out
}

func categoryTaglines(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	if wl := loadHomeProducts(ctx); wl != nil {
		for _, c := range wl.Categories {
			if c.Tagline != "" {
				out[c.Id] = c.Tagline
			}
		}
	}
	return out
}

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
	}
	return c
}

type entryPrice struct{ price, cycle string }

// entryPrices 每个商品的最低整机价：各方案里取 (基础价 + Σ 计价项最低价) 最小的那个。
// 计价项最低价见 entryPart。
func entryPrices(ctx context.Context, ids []int64) map[int64]entryPrice {
	out := map[int64]entryPrice{}
	if len(ids) == 0 {
		return out
	}
	type plan struct {
		productID int64
		cycle     string
		total     decimal.Decimal
	}
	plans := map[int64]*plan{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, product_id, COALESCE(billing_cycle,''), base_price::text FROM pricing_plans
		WHERE product_id = ANY($1) AND status = 1 AND deleted_at IS NULL AND COALESCE(billing_cycle,'') <> ''`, ids)
	if err != nil {
		return out
	}
	for rows.Next() {
		var id, pid int64
		var cyc, base string
		if rows.Scan(&id, &pid, &cyc, &base) == nil {
			plans[id] = &plan{productID: pid, cycle: cyc, total: money.Parse(base)}
		}
	}
	rows.Close()
	if len(plans) == 0 {
		return out
	}
	planIDs := make([]int64, 0, len(plans))
	for id := range plans {
		planIDs = append(planIDs, id)
	}
	// 带显示条件的规格（按线路出的带宽档 bw / bw_l2 …）互斥：同一规格名下只有一份会生效，
	// 起价里按「同名取最低」算一份，不能每条线路都加一遍。
	rows, err = globals.DB.Pool.Query(ctx, `
		SELECT pi.id, pi.plan_id, pi.price_type, pi.unit_price::text, pi.min_quantity,
		       COALESCE(st.name, ''),
		       (st.depends_on IS NOT NULL AND st.depends_on::text NOT IN ('null', '{}')),
		       COALESCE(st.input_type, ''), COALESCE(st.min_value::text, '')
		FROM pricing_items pi
		JOIN pricing_plans pp ON pp.id = pi.plan_id
		LEFT JOIN spec_templates st ON st.product_id = pp.product_id AND st.code = pi.spec_code AND st.deleted_at IS NULL
		WHERE pi.plan_id = ANY($1)`, planIDs)
	if err != nil {
		return out
	}
	type row struct {
		id, planID  int64
		specName    string
		conditional bool
		it          entryItem
	}
	var items []*row
	byID := map[int64]*row{}
	var tieredIDs []int64
	for rows.Next() {
		r := &row{}
		var unit, inputType, specMin string
		if rows.Scan(&r.id, &r.planID, &r.it.priceType, &unit, &r.it.minQty, &r.specName, &r.conditional, &inputType, &specMin) != nil {
			continue
		}
		if plans[r.planID] == nil {
			continue
		}
		r.it.unit = money.Parse(unit)
		r.it.numeric = numericInput[inputType]
		if r.it.numeric && specMin != "" {
			v := money.Parse(specMin)
			r.it.specMin = &v
		}
		items = append(items, r)
		byID[r.id] = r
		if r.it.priceType == "tiered" {
			tieredIDs = append(tieredIDs, r.id)
		}
	}
	rows.Close()
	if len(tieredIDs) > 0 {
		trows, err := globals.DB.Pool.Query(ctx, `
			SELECT pricing_item_id, tier_start::text, tier_end::text, unit_price::text, flat_fee::text
			FROM pricing_tiers WHERE pricing_item_id = ANY($1) ORDER BY pricing_item_id, tier_start`, tieredIDs)
		if err != nil {
			return out
		}
		for trows.Next() {
			var t entity.PricingTier
			if trows.Scan(&t.PricingItemId, &t.TierStart, &t.TierEnd, &t.UnitPrice, &t.FlatFee) != nil {
				continue
			}
			if r := byID[t.PricingItemId]; r != nil {
				r.it.tiers = append(r.it.tiers, t)
			}
		}
		trows.Close()
	}
	type condKey struct {
		planID int64
		name   string
	}
	condMin := map[condKey]decimal.Decimal{}
	for _, r := range items {
		p := plans[r.planID]
		part := entryPart(r.it)
		if r.conditional && r.specName != "" {
			k := condKey{r.planID, r.specName}
			if cur, ok := condMin[k]; !ok || part.LessThan(cur) {
				condMin[k] = part
			}
			continue
		}
		p.total = p.total.Add(part)
	}
	for k, part := range condMin {
		if p := plans[k.planID]; p != nil {
			p.total = p.total.Add(part)
		}
	}
	for _, p := range plans {
		cur, ok := out[p.productID]
		if !ok || p.total.LessThan(money.Parse(cur.price)) {
			out[p.productID] = entryPrice{price: p.total.StringFixed(2), cycle: p.cycle}
		}
	}
	return out
}

// numericInput 数值型规格的输入方式（与 upstream_resync_pending 扫旧取值同一组）。
var numericInput = map[string]bool{"number": true, "slider": true, "input": true}

// entryItem 起价用到的一条计价项。
type entryItem struct {
	priceType string
	unit      decimal.Decimal
	minQty    int
	tiers     []entity.PricingTier // tiered 才有，按 tier_start 升序
	numeric   bool                 // 规格是数值型（数据盘、系统盘……）
	specMin   *decimal.Decimal     // 数值型规格模板的下限，没配为 nil
}

// entryPart 一条计价项在「最便宜的配置」里的价。
//
//   - 数值型规格：按最小可选量算，量的取法与 calculate_price 一致——下限 >0 用下限；
//     下限为 0 / 没配时按计价项 min_quantity（0 就是 0）。以前阶梯一律取最低一档起始量，
//     魔方 V10 的数据盘区间从 1GB 起、下限却是 0（= 不加），起价就按 1GB 多算了一份：
//     客户卡片「¥50.25 起」，点进去默认配置 ¥50.00。
//   - 下拉规格（tier_start 是选项值不是数量）：各档里最便宜的一档。
//   - 按量：数值型同上；其余至少 1 份（原口径）。固定：单价。
func entryPart(it entryItem) decimal.Decimal {
	switch it.priceType {
	case "fixed":
		return it.unit
	case "tiered":
		if it.numeric {
			return pricing_service.TieredSubtotal(it.tiers, entryQty(it), it.unit)
		}
		var low *decimal.Decimal
		for _, t := range it.tiers {
			v := money.Parse(t.FlatFee).Add(money.Parse(t.UnitPrice).Mul(money.Parse(t.TierStart)))
			if low == nil || v.LessThan(*low) {
				low = &v
			}
		}
		if low == nil {
			return decimal.Zero
		}
		return *low
	default: // per_unit
		if it.numeric {
			return it.unit.Mul(entryQty(it))
		}
		q := it.minQty
		if q < 1 {
			q = 1
		}
		return it.unit.Mul(decimal.NewFromInt(int64(q)))
	}
}

// entryQty 数值型规格的最小可选量：前端按下限填，下限不是正数时询价按 min_quantity 算
// （calculate_price：qty 不为正就取 MinQuantity）。
func entryQty(it entryItem) decimal.Decimal {
	if it.specMin != nil && it.specMin.IsPositive() {
		return *it.specMin
	}
	return decimal.NewFromInt(int64(it.minQty))
}
