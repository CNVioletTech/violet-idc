package order_service

import (
	"context"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 非商品行的订单履约状态（orders.extra.fulfillment）。
//
// 一张订单可以同时有域名行、企业邮箱行（统一购物车一起结算），各业务只知道自己那几行的结果。
// 各业务把自己的状态写进 orders.extra.fulfillment_parts.<kind>，总状态 orders.extra.fulfillment
// 由全部分项合出来，谁后写都不会把别的业务的结果盖掉：
//
//	有一项 processing → processing
//	否则有一项 suspended → suspended
//	否则全部 done → done；全部 failed → failed；其余 → partial
//
// 不给 orders.status 加新值：付了款就是已支付，钱退了多少看退款单。
const (
	FulfillProcessing = "processing"
	FulfillDone       = "done"
	FulfillPartial    = "partial"
	FulfillFailed     = "failed"
	FulfillSuspended  = "suspended"
)

// MergeFulfillment 把各业务的分项状态合成订单总状态（纯函数，便于测试）。
func MergeFulfillment(parts map[string]string) string {
	if len(parts) == 0 {
		return ""
	}
	var processing, suspended, done, failed, partial int
	for _, st := range parts {
		switch st {
		case FulfillProcessing:
			processing++
		case FulfillSuspended:
			suspended++
		case FulfillDone:
			done++
		case FulfillFailed:
			failed++
		case FulfillPartial:
			partial++
		}
	}
	switch {
	case processing > 0:
		return FulfillProcessing
	case suspended > 0:
		return FulfillSuspended
	case partial == 0 && failed == 0 && done > 0:
		return FulfillDone
	case partial == 0 && done == 0 && failed > 0:
		return FulfillFailed
	case done+failed+partial == 0:
		return ""
	}
	return FulfillPartial
}

// SetExtFulfillment 写一个业务的分项状态并重算订单总状态（单条 UPDATE 里完成，并发写互不覆盖）。
// state 为空表示该业务在这张订单里没有已付款的行（删掉分项）。
func SetExtFulfillment(ctx context.Context, orderID int64, kind, state string) {
	if globals.DB == nil || globals.DB.Pool == nil || orderID <= 0 || kind == "" {
		return
	}
	// 先在行锁里改分项，再按全部分项重算总状态
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxWarnf(ctx, "order %d set fulfillment(%s): %v", orderID, kind, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var raw map[string]any
	if err := tx.QueryRow(ctx, `SELECT COALESCE(extra->'fulfillment_parts', '{}'::jsonb) FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&raw); err != nil {
		hlog.CtxWarnf(ctx, "order %d set fulfillment(%s): %v", orderID, kind, err)
		return
	}
	parts := map[string]string{}
	for k, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			parts[k] = s
		}
	}
	if state == "" {
		delete(parts, kind)
	} else {
		parts[kind] = state
	}
	total := MergeFulfillment(parts)
	if _, err := tx.Exec(ctx, `UPDATE orders SET extra = jsonb_set(jsonb_set(COALESCE(extra, '{}'::jsonb),
		'{fulfillment_parts}', $2::jsonb), '{fulfillment}', to_jsonb($3::text)), updated_at = NOW()
		WHERE id = $1 AND (COALESCE(extra->>'fulfillment', '') <> $3 OR COALESCE(extra->'fulfillment_parts', '{}'::jsonb) <> $2::jsonb)`,
		orderID, parts, total); err != nil {
		hlog.CtxWarnf(ctx, "order %d set fulfillment(%s): %v", orderID, kind, err)
		return
	}
	_ = tx.Commit(ctx)
}
