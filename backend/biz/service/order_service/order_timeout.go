package order_service

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// CancelExpiredOrders 批量取消超时未支付的订单 (status=0 且已过 expires_at)。
// 对应 architecture.md 附录 B 的 order_timeout 定时任务；返回本次取消的订单数。
//
// 订单创建时优惠券只做引用不核销（核销发生在支付成功后），
// 因此取消未支付订单无需回滚优惠券状态。
//
// **订单和它的 pending 支付单必须一起收尾**，而且要在同一个事务里。
// 只改 orders 的话，那张 status=0 的 payments 记录会永远挂着：
//   - 支付列表/对账页上是一条永不消失的"待支付"，账实对不上；
//   - alipay_notify / wechat_notify 只认 status==paymentStatusPending 就受理回调，
//     于是用户在订单被取消之后**仍然可以把这笔钱付掉** —— 网关回调进来，
//     支付单被置成功、钱到账，而订单已经是"已取消"，永远不会开通任何资源。
//     用户付了钱什么都没拿到，退款只能人工发现、人工处理。
func CancelExpiredOrders(ctx context.Context) int64 {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders begin tx failed: %v", err)
		return 0
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交成功后回滚是 no-op

	// 三步：先找出候选 → 锁住它们名下的支付单 → 再按条件取消。
	// 加锁顺序（payments → orders → asset_accounts）与取消/回调/组合支付回退一致，
	// 网关回调正在入账的单会等它提交，提交后 NOT EXISTS 看到成功的支付单就跳过这单，
	// 由回调那边把订单置已支付（回调看到的仍是待支付）。
	candidates, err := collectInts(tx.Query(ctx,
		`SELECT id FROM orders WHERE status = 0 AND expires_at IS NOT NULL AND expires_at < NOW() ORDER BY id`))
	if err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders list failed: %v", err)
		return 0
	}
	if len(candidates) == 0 {
		return 0
	}
	if _, err = collectInts(tx.Query(ctx,
		`SELECT id FROM payments WHERE related_type = 'order' AND related_id = ANY($1) ORDER BY id FOR UPDATE`, candidates)); err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders lock payments failed: %v", err)
		return 0
	}
	orderIDs, err := collectInts(tx.Query(ctx,
		`UPDATE orders
		 SET status = 2, cancelled_at = NOW(), updated_at = NOW()
		 WHERE id = ANY($1) AND status = 0 AND expires_at IS NOT NULL AND expires_at < NOW()
		   AND NOT EXISTS (SELECT 1 FROM payments p WHERE p.related_type = 'order' AND p.related_id = orders.id
		                     AND p.status = 1 AND COALESCE(p.payment_gateway, '') <> 'internal')
		 RETURNING id`, candidates))
	if err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders failed: %v", err)
		return 0
	}
	if skipped := len(candidates) - len(orderIDs); skipped > 0 {
		hlog.CtxWarnf(ctx, "CancelExpiredOrders: %d 单已过期但名下有外部渠道收款成功的支付单，未取消，等回调/人工处置", skipped)
	}
	if len(orderIDs) == 0 {
		return 0
	}

	// 同批订单下所有还挂着的支付单一并关闭（3 = 已关闭，口径见 repo/payment_repo.go）。
	if _, err = tx.Exec(ctx,
		`UPDATE payments
		 SET status = $1, updated_at = NOW()
		 WHERE status = $2 AND related_type = 'order' AND related_id = ANY($3)`,
		paymentStatusClosed, paymentStatusPending, orderIDs); err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders close payments failed: %v", err)
		return 0
	}

	// 组合支付先扣的余额随超时取消一起退回
	for _, id := range orderIDs {
		if err = releaseHeldBalance(ctx, tx, id); err != nil {
			hlog.CtxErrorf(ctx, "CancelExpiredOrders release held balance order=%d failed: %v", id, err)
			return 0
		}
	}

	if err = tx.Commit(ctx); err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders commit failed: %v", err)
		return 0
	}
	return int64(len(orderIDs))
}

// ClosePendingPayments 关闭超时仍未支付的、不挂订单的在线支付单（主要是充值）。
//
// 用户点了「充值」又没扫码，支付单就一直「处理中」挂在收支明细里，内测用户
// 一天点出九条。超过 PaymentExpireDuration 就标记关闭（3）。
// 线下转账/人工确认的不关：那本来就是等财务确认的，几天都正常。
// 关闭后网关如果仍回调"已支付"（用户拖到最后一刻才扫码），充值类支付单照样入账，
// 见 payment_service.handleGatewayPaid —— 充值不存在"同一订单收两次"的问题。
func ClosePendingPayments(ctx context.Context) int64 {
	minutes := int64(PaymentExpireDuration() / time.Minute)
	if minutes <= 0 {
		return 0
	}
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE payments
		 SET status = $1, updated_at = NOW()
		 WHERE status = $2
		   AND COALESCE(related_type, '') <> 'order'
		   AND payment_method NOT IN ('offline', 'manual', 'usdt')
		   AND created_at < NOW() - ($3 || ' minutes')::interval`,
		paymentStatusClosed, paymentStatusPending, strconv.FormatInt(minutes, 10))
	if err != nil {
		hlog.CtxErrorf(ctx, "ClosePendingPayments failed: %v", err)
		return 0
	}
	return tag.RowsAffected()
}

// collectInts 把一个只有一列 bigint 的结果集读成切片（rows 为 nil 或出错时原样返回错误）。
func collectInts(rows pgx.Rows, err error) ([]int64, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
