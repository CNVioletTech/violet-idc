// Package catalog 用户端商品目录页的聚合接口。
//
// 目录页一屏要的东西——分类列表（带商品数）、每个商品的起价/周期/分类名/是否热门——
// 分散在 products / product_categories / pricing_plans / site_blocks 四张表里，
// 老的 /api/v1/products 只给商品主表字段（分类名都是空的，更没有价格），
// 前端拼不出像样的卡片。这里一次查齐，前端只管渲染。
//
// 只返回**能买**的商品：上架 + 至少一个启用且带计费周期的计价方案。没有计价方案
// （或方案没填周期）的商品点进去也下不了单，摆出来只会制造报错。所在分类被删 / 停用 / 上级停用的
// 也不返回（2.6.0.0 跟进 #14：客户新购会被拦回 60723；以前分类列表里没有它、商品却还列着）。
// 这个接口只给买家用（控制台 / 访客选购、概览页推荐、经典版选购、官网「产品」），后台代客下单选商品走
// 管理端商品列表，不受影响。
//
// 分类最多两级：返回扁平列表（一级后面紧跟它的子分类），带 parent_id 由前端组树；
// count 是子树口径（自身 + 子分类的可售商品），组装规则见 product_service.BuildCategoryNav。
package catalog

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/repo"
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

	hot := hotProductIDs(ctx) // 要另查库，得在下面的结果集打开之前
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
		  AND `+repo.BuyerVisibleProductCond("p.category_id")+`
		ORDER BY p.sort_order ASC, p.id ASC`)
	if err != nil {
		hlog.CtxErrorf(ctx, "catalog overview: 查询商品失败: %v", err)
		return nil, code.SystemError
	}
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
	// 起价 = 基础价 + 每个计价项的最低档 + 必选的随周期附加项：跟随上游的商品基础价是 0、
	// 钱全在档位里，只看 base_price 目录上就是「$0 起」。口径见 pricing_service.EntryPrices，
	// 官网、商店卡片用的是同一份。
	if entry := pricing_service.EntryPrices(ctx, ids); len(entry) > 0 {
		for i := range out.Products {
			if e, ok := entry[out.Products[i].Id]; ok {
				out.Products[i].Price = trimPrice(e.Price)
				out.Products[i].Cycle = cycleLabel(e.Cycle)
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
			if t := firstTaglineLine(c.Tagline); t != "" {
				out[c.Id] = t
			}
		}
	}
	return out
}

// firstTaglineLine 分类标语的第一行。后台「官网商品」里的分类说明可以写多行：第一行是一句话说明，
// 后面几行是官网分类介绍卡上的要点（sitecms.splitTagline）。目录页只拿它当副标题，只给第一行——
// 以前只能写一行，老的调用方看到的形状不变；多行原样给出去会被页面挤成一行。
func firstTaglineLine(t string) string {
	for _, l := range strings.Split(strings.ReplaceAll(t, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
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
