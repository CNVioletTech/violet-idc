package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/structpb"
)

// snapshotChange 在 service_instance 发生 renew/upgrade/downgrade 时写入 pricing_snapshots
// 满足架构 §5.1: "购买和每次变配都产生新快照"
//
// changeType: renew/upgrade/downgrade（写入 plan_snapshot.change_type 字段）
// pricePerCycle: 单周期价格（来自 pricing_service.CalculatePrice/RenewalPreview）
// totalAmount: 本次变更总价（含周期数与折扣）= final_price
func snapshotChange(ctx context.Context, si *entity.ServiceInstance, changeType, pricePerCycle, totalAmount string, specs *structpb.Struct) {
	specsJSON := map[string]any{"specs": map[string]any{}}
	if specs != nil {
		specsJSON["specs"] = specs.AsMap()
	}
	specsJSON["change_type"] = changeType
	planJSON, _ := sonic.Marshal(specsJSON)
	itemsJSON, _ := sonic.Marshal(map[string]any{"per_cycle": pricePerCycle})

	billingCycle := string(si.BillingCycle)

	// 当前最高 version + 1
	var nextVer int32 = 1
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM pricing_snapshots WHERE service_instance_id = $1`, si.Id)
	_ = row.Scan(&nextVer)

	_, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO pricing_snapshots (
			service_instance_id, plan_snapshot, items_snapshot, base_price, discount_amount,
			final_price, billing_type, billing_cycle, version, effective_from, created_at
		) VALUES ($1, $2::jsonb, $3::jsonb, $4::numeric, 0, $5::numeric, $6, $7, $8, NOW(), NOW())`,
		si.Id, string(planJSON), string(itemsJSON), pricePerCycle, totalAmount, si.BillingType, billingCycle, nextVer)
	if err != nil {
		hlog.CtxWarnf(ctx, "snapshotChange failed (non-fatal): %v", err)
	}
}

// computeCyclePrice 调用 pricing_service.CalculatePrice 等价的 SQL 路径，
// 直接查询 pricing_plans/items 计算单周期价格（避免循环依赖）
//
// 简化算法: 取 product 下 priority 最高的 active pricing_plan，
//
//	sum(items.unit_price * item.spec_quantity)。
//
// 找不到时返回 "0.00"
func computeCyclePrice(ctx context.Context, productID int64) string {
	var planID int64
	row := globals.DB.Pool.QueryRow(ctx, `
		SELECT id FROM pricing_plans
		WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL
		ORDER BY priority DESC, id DESC LIMIT 1`, productID)
	if err := row.Scan(&planID); err != nil || planID == 0 {
		return "0.00"
	}

	var total string
	row = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(unit_price::numeric * GREATEST(min_quantity,1)),0)::text
		FROM pricing_items
		WHERE plan_id = $1`, planID)
	_ = row.Scan(&total)
	return money.Normalize(total)
}

// applyCycleDiscount 与 pricing_service.RenewalPreview 一致的周期折扣
func applyCycleDiscount(perCycle string, periods int32) string {
	subtotal := money.Parse(perCycle).Mul(decimal.NewFromInt(int64(periods)))
	rate := decimal.RequireFromString("1.00")
	switch periods {
	case 3:
		rate = decimal.RequireFromString("0.95")
	case 6:
		rate = decimal.RequireFromString("0.90")
	case 12:
		rate = decimal.RequireFromString("0.85")
	case 24:
		rate = decimal.RequireFromString("0.80")
	case 36:
		rate = decimal.RequireFromString("0.75")
	}
	return money.Format(subtotal.Mul(rate))
}
