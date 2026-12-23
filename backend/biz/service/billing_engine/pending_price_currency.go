package billing_engine

import (
	"context"

	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// convertLegacyPendingPrices 以前约降配，暂存的降配后单价是方案币种的数字，续费却当本位币收。没记币种
// （extra.pending_currency）的是升级以前约的：按方案的币种折算一次、补上币种。这一轮读不到方案（停用了、查询失败）的、
// 没有可用汇率的先不动，下一轮再试：当成本位币记下来就再也不会折算了，70 外币会变成 70 元。
func convertLegacyPendingPrices(ctx context.Context) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, product_id, COALESCE(billing_cycle, ''), extra->>'pending_price', COALESCE(extra->>'pending_since', '')
		FROM service_instances
		WHERE deleted_at IS NULL AND extra ? 'pending_specs' AND NOT extra ? 'pending_currency'
		  AND COALESCE(extra->>'pending_price', '') <> ''
		ORDER BY id ASC LIMIT 500`)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing_cycle_check: query legacy pending prices failed: %v", err)
		return
	}
	type legacy struct {
		id, productID       int64
		cycle, price, since string
	}
	var list []legacy
	for rows.Next() {
		var l legacy
		if err := rows.Scan(&l.id, &l.productID, &l.cycle, &l.price, &l.since); err == nil {
			list = append(list, l)
		}
	}
	rows.Close()
	for _, l := range list {
		r, rc := pricing_service.Get().ResolvePlan(ctx, l.productID, pricing_service.CycleCodeLoose(l.cycle), 0)
		if rc != code.PricingSuccess || r.Plan == nil {
			hlog.CtxDebugf(ctx, "billing_cycle_check: si=%d 读不到方案（code=%d），降配后的单价 %s 先不折算", l.id, rc, l.price)
			continue
		}
		ccy := string(r.Plan.Currency) // 空的就是本位币
		price, _, err := currency.ToBase(ctx, globals.DB.Pool, l.price, ccy)
		if err != nil {
			hlog.CtxErrorf(ctx, "billing_cycle_check: si=%d 降配后的单价是 %s %s，没有可用汇率，先不折算: %v", l.id, l.price, ccy, err)
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances
			SET extra = extra || jsonb_build_object('pending_price', $2::text, 'pending_currency', $3::text), updated_at = NOW()
			WHERE id = $1 AND extra ? 'pending_specs' AND NOT extra ? 'pending_currency'
			  AND COALESCE(extra->>'pending_since', '') = $4`, l.id, price, currency.Base(), l.since); err != nil {
			hlog.CtxErrorf(ctx, "billing_cycle_check: si=%d 折算降配后的单价失败: %v", l.id, err)
		}
	}
}
