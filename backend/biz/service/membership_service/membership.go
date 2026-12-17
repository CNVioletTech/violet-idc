// Package membership_service 会员等级：消费累计、自动升级、折扣解析。
//
// 折扣管道约定（阶段 B 统一）：最终价 = 原价 × 周期折扣 × 等级折扣 − 优惠券。
// B1 分销上线后，代理折扣在 ResolveDiscount 内优先于会员折扣返回。
package membership_service

import (
	"context"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/promotion_policy"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// Discount 当前租户生效的身份折扣（与活动折扣同一个类型，见 promotion_policy.Discount）。
type Discount = promotion_policy.Discount

// ResolveDiscount 解析租户对某商品的身份折扣。代理折扣优先于会员折扣（二选一）。
//
// 每个等级除默认折扣外，还可以按商品或分类单独设置（level_product_discounts）：
// 取值优先级 商品专属 > 所属分类 > 等级默认；设为 1 表示该商品不参与折扣。
// 分类含子分类：给一级分类设的折扣对它子分类下的商品同样生效，子分类自己设了的以子分类为准。
// productID<=0（比如购物车总览）只用等级默认值。
// 无折扣/查询失败返回 Rate=1。
func ResolveDiscount(ctx context.Context, tenantID, productID int64) Discount {
	none := Discount{Rate: decimal.NewFromInt(1)}
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return none
	}
	categories := productCategories(ctx, productID)

	var levelID int64
	var name, rateStr string
	// 1) 已通过审核的代理 → 代理等级采购折扣
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT rl.id, rl.name, rl.discount::text
		FROM resellers r
		JOIN reseller_levels rl ON rl.id = r.level_id AND rl.status = 1
		WHERE r.tenant_id = $1 AND r.status = 2`, tenantID).Scan(&levelID, &name, &rateStr)
	if err == nil {
		rate := effectiveRate(ctx, KindReseller, levelID, productID, categories, rateStr)
		if rate.GreaterThan(decimal.Zero) && rate.LessThan(decimal.NewFromInt(1)) {
			return Discount{Rate: rate, Name: name + "代理"}
		}
	}
	// 2) 会员等级折扣
	err = globals.DB.Pool.QueryRow(ctx, `
		SELECT ml.id, ml.name, ml.discount::text
		FROM tenants t
		JOIN membership_levels ml ON ml.level = t.level AND ml.status = 1
		WHERE t.id = $1 AND t.deleted_at IS NULL AND t.level > 0`, tenantID).
		Scan(&levelID, &name, &rateStr)
	if err != nil {
		return none
	}
	rate := effectiveRate(ctx, KindMembership, levelID, productID, categories, rateStr)
	if rate.LessThanOrEqual(decimal.Zero) || rate.GreaterThanOrEqual(decimal.NewFromInt(1)) {
		return none
	}
	return Discount{Rate: rate, Name: name}
}

// 等级类型，与 level_product_discounts.kind 一致
const (
	KindMembership int16 = 1
	KindReseller   int16 = 2
)

// productCategories 商品所属分类及其各级上级，近的在前（[子分类, 一级分类]）；查不到返回 nil。
func productCategories(ctx context.Context, productID int64) []int64 {
	if productID <= 0 {
		return nil
	}
	var cid int64
	if err := globals.DB.Pool.QueryRow(ctx,
		// 不过滤已删除：新下单在前面就被「商品不存在」拦了，走到这里的已删除商品只会是老实例的续费 / 变配，
		// 分类折扣照样要算，不能因为商品被删就涨价
		`SELECT category_id FROM products WHERE id = $1`, productID).Scan(&cid); err != nil || cid <= 0 {
		return nil
	}
	if lineage := repo.NewProductRepo().CategoryLineage(ctx, cid); len(lineage) > 0 {
		return lineage
	}
	return []int64{cid}
}

// effectiveRate 该等级对该商品的最终折扣率：商品专属 > 分类（近的优先）> 等级默认。
// 默认值解析失败按 1（无折扣）处理。
func effectiveRate(ctx context.Context, kind int16, levelID, productID int64, categories []int64, defaultRate string) decimal.Decimal {
	rate, err := decimal.NewFromString(defaultRate)
	if err != nil {
		rate = decimal.NewFromInt(1)
	}
	if productID <= 0 {
		return rate
	}
	if categories == nil {
		categories = []int64{}
	}
	var productRate *decimal.Decimal
	categoryRates := map[int64]decimal.Decimal{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT target_type, target_id, discount::text FROM level_product_discounts
		WHERE kind = $1 AND level_id = $2
		  AND ((target_type = 1 AND target_id = $3) OR (target_type = 2 AND target_id = ANY($4)))`,
		kind, levelID, productID, categories)
	if err != nil {
		return rate
	}
	defer rows.Close()
	for rows.Next() {
		var tt int16
		var tid int64
		var ds string
		if rows.Scan(&tt, &tid, &ds) != nil {
			continue
		}
		d, perr := decimal.NewFromString(ds)
		if perr != nil {
			continue
		}
		if tt == 1 {
			productRate = &d
		} else if tt == 2 {
			categoryRates[tid] = d
		}
	}
	return pickRate(rate, productRate, nearestCategoryRate(categories, categoryRates))
}

// nearestCategoryRate 沿 [子分类, 一级分类] 取第一个配了折扣的：子分类自己设了的压过一级分类。
func nearestCategoryRate(lineage []int64, rates map[int64]decimal.Decimal) *decimal.Decimal {
	for _, id := range lineage {
		if d, ok := rates[id]; ok {
			return &d
		}
	}
	return nil
}

// pickRate 折扣取值优先级：商品专属 > 分类 > 等级默认。纯函数，便于测试。
func pickRate(defaultRate decimal.Decimal, productRate, categoryRate *decimal.Decimal) decimal.Decimal {
	if productRate != nil {
		return *productRate
	}
	if categoryRate != nil {
		return *categoryRate
	}
	return defaultRate
}

// AccrueSpent 订单支付成功后累计租户消费并按门槛自动升级。
// 在余额支付与网关回调两条成功路径上调用；失败仅告警不影响支付流程。
func AccrueSpent(ctx context.Context, tenantID int64, amount string) {
	if tenantID <= 0 || amount == "" || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenants SET total_spent = total_spent + $2::numeric, updated_at = NOW()
		WHERE id = $1`, tenantID, amount); err != nil {
		hlog.CtxWarnf(ctx, "membership: accrue spent failed tenant=%d: %v", tenantID, err)
		return
	}
	upgradeTenant(ctx, tenantID)
}

// DeductSpent 退款成功后冲减租户累计消费，并按新的累计额重算等级（**允许降级**）。
//
// 全仓此前没有任何 total_spent 的递减写入点，等级重算 SQL 也只升不降：
// 下单支付 → 申请退款并获批 → total_spent 不变、等级已升且永不回落，
// 此后所有订单都享受这个刷出来的等级折扣。ReverseByOrder 早就处理了佣金冲回，
// 唯独消费累计没有对应路径。
//
// total_spent 用 GREATEST(...,0) 兜底：历史数据里可能存在退款额大于累计额的单
// （累计逻辑上线前的订单退款），不能把累计消费写成负数。
func DeductSpent(ctx context.Context, tenantID int64, amount string) {
	if tenantID <= 0 || amount == "" || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	amt, err := decimal.NewFromString(amount)
	if err != nil || !amt.IsPositive() {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenants SET total_spent = GREATEST(total_spent - $2::numeric, 0), updated_at = NOW()
		WHERE id = $1`, tenantID, amt.String()); err != nil {
		hlog.CtxWarnf(ctx, "membership: deduct spent failed tenant=%d: %v", tenantID, err)
		return
	}
	recalibrateTenant(ctx, tenantID)
}

// recalibrateTenant 按累计消费把租户等级重算到应有的等级（**可升可降**）。
// 与 upgradeTenant 的唯一差别就是没有 max_level > t.level 这个只升不降的条件。
func recalibrateTenant(ctx context.Context, tenantID int64) {
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenants t SET level = sub.max_level, updated_at = NOW()
		FROM (
			SELECT COALESCE(MAX(ml.level), 0) AS max_level
			FROM membership_levels ml, tenants t2
			WHERE ml.status = 1 AND t2.id = $1
			  AND ml.upgrade_threshold <= t2.total_spent
		) sub
		WHERE t.id = $1 AND sub.max_level <> t.level`, tenantID); err != nil {
		hlog.CtxWarnf(ctx, "membership: recalibrate tenant %d failed: %v", tenantID, err)
	}
}

// upgradeTenant 按累计消费把租户提升到可达的最高启用等级（只升不降）。
func upgradeTenant(ctx context.Context, tenantID int64) {
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenants t SET level = sub.max_level, updated_at = NOW()
		FROM (
			SELECT COALESCE(MAX(ml.level), 0) AS max_level
			FROM membership_levels ml, tenants t2
			WHERE ml.status = 1 AND t2.id = $1
			  AND ml.upgrade_threshold <= t2.total_spent
		) sub
		WHERE t.id = $1 AND sub.max_level > t.level`, tenantID); err != nil {
		hlog.CtxWarnf(ctx, "membership: upgrade tenant %d failed: %v", tenantID, err)
	}
}

// RecalibrateAll 全量校准（每日 cron 兜底：等级配置调整后修正存量租户）。
func RecalibrateAll(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenants t SET level = sub.max_level, updated_at = NOW()
		FROM (
			SELECT t2.id AS tid, COALESCE(MAX(ml.level), 0) AS max_level
			FROM tenants t2
			LEFT JOIN membership_levels ml
				ON ml.status = 1 AND ml.upgrade_threshold <= t2.total_spent
			WHERE t2.deleted_at IS NULL
			GROUP BY t2.id
		) sub
		WHERE t.id = sub.tid AND sub.max_level > t.level`); err != nil {
		hlog.CtxWarnf(ctx, "membership: recalibrate all failed: %v", err)
	}
}
