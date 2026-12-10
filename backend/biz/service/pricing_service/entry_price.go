package pricing_service

// 商品「¥xx 起」的起价：控制台目录（/api/v1/catalog/overview）、官网商品卡（sitecms）、
// 独立商店卡片（/api/v1/product-prices）共用这一份，口径要和选购页的默认合计对得上。
//
// 以前只有控制台目录这样算，官网和商店卡片只取最低的 base_price：托管商品基础价 360/月、
// 「独立 IP」只有一个选项 +40（等于必选），官网卡片写「¥360 起」，点进去默认合计 400。

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// EntryPrice 一个商品的起价。Price 是两位小数的金额字符串（显示前自己去尾零），
// Cycle 是起价那张方案的计费周期存储值（monthly…）。
type EntryPrice struct {
	Price string
	Cycle string
}

// EntryPrices 每个商品的最低整机价：各启用、带周期的方案里，取
//
//	基础价 + Σ 每个计价项最便宜的那一档（entryPart） + Σ 必选的随周期附加项
//
// 最小的那个。没有这种方案的商品不在结果里（调用方自己决定退回什么）。
//
//   - 选购页上每个规格都有默认值（下拉默认第一项或指定项），不存在「不选」，所以每个计价项都要算；
//     计价项最便宜一档的取法见 entryPart。
//   - 带显示条件的规格（按线路出的带宽档 bw / bw_l2 …）互斥：同一规格名下只有一份会生效，
//     按「同名取最低」算一份，不能每条线路都加一遍。
//   - 必选附加项（增值服务勾了必选、启用、随主商品周期）选购页自动计入合计，起价也算；
//     一次性的附加项和开通费一样不算进「每期多少钱」。
func EntryPrices(ctx context.Context, ids []int64) map[int64]EntryPrice {
	out := map[int64]EntryPrice{}
	if len(ids) == 0 || globals.DB == nil || globals.DB.Pool == nil {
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
		hlog.CtxWarnf(ctx, "pricing: 起价查询方案失败: %v", err)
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
		hlog.CtxWarnf(ctx, "pricing: 起价查询计价项失败: %v", err)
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
			hlog.CtxWarnf(ctx, "pricing: 起价查询阶梯失败: %v", err)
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
	addons := requiredAddonTotals(ctx, ids)
	for _, p := range plans {
		total := p.total.Add(addons[p.productID])
		cur, ok := out[p.productID]
		if !ok || total.LessThan(money.Parse(cur.Price)) {
			out[p.productID] = EntryPrice{Price: total.StringFixed(2), Cycle: p.cycle}
		}
	}
	return out
}

// requiredAddonTotals 每个商品必选的随周期附加项合计（product_addons：required、启用、billing_type=1）。
// 附加项价格是「每个周期」的价，选购页不分周期长短直接加进合计（见前端 use-configure 的 addonTotal），这里同口径。
func requiredAddonTotals(ctx context.Context, ids []int64) map[int64]decimal.Decimal {
	out := map[int64]decimal.Decimal{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT product_id, COALESCE(SUM(price), 0)::text FROM product_addons
		WHERE product_id = ANY($1) AND required AND status = 1 AND billing_type = 1
		GROUP BY product_id`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "pricing: 起价查询必选附加项失败: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var sum string
		if rows.Scan(&pid, &sum) == nil {
			out[pid] = money.Parse(sum)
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
			return TieredSubtotal(it.tiers, entryQty(it), it.unit)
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
