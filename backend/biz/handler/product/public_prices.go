package product

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// PublicPrices GET /api/v1/product-prices?ids=1,2,3
//
// 一批商品的起价与对应周期，匿名可访问。起价和控制台目录、官网卡片同一口径
// （pricing_service.EntryPrices：基础价 + 各计价项最便宜一档 + 必选附加项，和选购页默认合计对得上）；
// 没有带周期的方案时退回最低 base_price。
//
// 为什么单独一个接口：公开商品列表返回的是 products 表本身，没有价格；
// 而独立商店的列表页要显示「¥99 起 / 月」，不显示价格的商店没人会点进去。
// 控制台的 /v1/catalog/overview 里有同样的计算，但那个接口要登录、且一次性
// 把整个目录连描述带回来，商店按页取更合适。
//
// 只算 status=1 的上架商品，与公开列表同一口径；批量上限 200 个 id。
func PublicPrices(ctx context.Context, c *app.RequestContext) {
	raw := strings.TrimSpace(c.Query("ids"))
	if raw == "" {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []any{}})
		return
	}
	ids := make([]int64, 0, 32)
	for _, part := range strings.Split(raw, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
			if len(ids) >= 200 {
				break
			}
		}
	}
	if len(ids) == 0 {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []any{}})
		return
	}

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT p.id,
		       COALESCE((SELECT MIN(pp.base_price)::text FROM pricing_plans pp
		                 WHERE pp.product_id = p.id AND pp.status = 1 AND pp.deleted_at IS NULL), ''),
		       COALESCE((SELECT pp.billing_cycle FROM pricing_plans pp
		                 WHERE pp.product_id = p.id AND pp.status = 1 AND pp.deleted_at IS NULL
		                 ORDER BY pp.base_price ASC LIMIT 1), '')
		FROM products p
		WHERE p.id = ANY($1) AND p.status = 1 AND p.deleted_at IS NULL`, ids)
	if err != nil {
		hlog.CtxErrorf(ctx, "[SHOP] 公开起价查询失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()

	type priceItem struct {
		Id    int64  `json:"id"`
		Price string `json:"price"`
		Cycle string `json:"cycle"`
	}
	list := []priceItem{}
	for rows.Next() {
		var it priceItem
		if rows.Scan(&it.Id, &it.Price, &it.Cycle) != nil {
			continue
		}
		it.Price = trimZeros(it.Price)
		list = append(list, it)
	}
	rows.Close()
	found := make([]int64, len(list))
	for i := range list {
		found[i] = list[i].Id
	}
	entry := pricing_service.EntryPrices(ctx, found)
	for i := range list {
		if e, ok := entry[list[i].Id]; ok {
			// cycle 照旧回存储值（monthly…），商店模板自己翻译
			list[i].Price, list[i].Cycle = trimZeros(e.Price), e.Cycle
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// trimZeros 去掉金额的小数尾零：19.9000 → 19.9，20.0000 → 20。
func trimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}
