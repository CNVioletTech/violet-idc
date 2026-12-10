package order_service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/configrows"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// RunOrderTimeout 定时任务 order_timeout（每 10 分钟，internal/app/billing_events.go）和后台「补跑」做的同一件事：
// 先取消超时未付的订单（连同它们名下的待支付单），再关闭超时没付的充值待支付单——在线渠道按「充值单超时(分钟)」，
// 对公转账 / USDT 按「线下充值单超时(天)」（ClosePendingPayments）。返回取消的订单数、关闭的支付单数。
//
// 以前定时任务只做了前一半，后一半只写进了后台手动补跑（billing_engine.runOrderTimeout）：e54ac3a5 的
// 「order_timeout 顺带关闭超时未支付的充值单」、v26-polish 的「线下充值单 7 天自动关」都从来没有按时跑过，
// 只在管理员手动补跑 order_timeout 时才关。两处现在都调这一个函数，不会再一处有、一处没有。
func RunOrderTimeout(ctx context.Context) (cancelled, closed int64) {
	return CancelExpiredOrders(ctx), ClosePendingPayments(ctx)
}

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
	n, err := closePendingPayments(ctx,
		`COALESCE(related_type, '') <> 'order'
		   AND payment_method NOT IN ('offline', 'manual', 'usdt')
		   AND created_at < NOW() - ($5 || ' minutes')::interval`,
		"", "", strconv.FormatInt(minutes, 10))
	if err != nil {
		hlog.CtxErrorf(ctx, "ClosePendingPayments failed: %v", err)
		return 0
	}
	return n + closeStaleOfflineRecharges(ctx)
}

// offlineRechargeExpireKey 线下充值单超时（天）的系统配置键（internal/configrows 出厂 7；0 = 不自动关）。
const offlineRechargeExpireKey = "billing.offline_recharge_expire_days"

// offlineRechargeExpireDefaultDays 配置读不到（表里没有这一行）时的默认值，与出厂值一致。
const offlineRechargeExpireDefaultDays = 7

// OfflineRechargeExpireDays 对公转账 / USDT 充值待支付单多少天没动静就自动关闭；0 = 不自动关（2.6.0.0 之前的行为）。
func OfflineRechargeExpireDays(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	v := strings.TrimSpace(configrows.Get(ctx, globals.DB.Pool, offlineRechargeExpireKey))
	if v == "" {
		return offlineRechargeExpireDefaultDays
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		hlog.CtxWarnf(ctx, "系统配置 %s=%q 不是非负整数，按出厂 %d 天", offlineRechargeExpireKey, v, offlineRechargeExpireDefaultDays)
		return offlineRechargeExpireDefaultDays
	}
	return n
}

// closeStaleOfflineRecharges 关闭放了太久、没人会再处理的线下充值待支付单（v26-polish B3）。
//
// 线下转账 / USDT 的待支付单原来一律不自动关（上面 ClosePendingPayments 的条件）：等财务确认几天都正常。
// 但客户点了「对公转账充值」又不转账、不传凭证，这张单就永远挂在支付记录和审批中心里。订单的付款单随订单超时取消一起关
// （CancelExpiredOrders），只有充值单没人收尾。现在只关同时满足下面几条的：
//   - 充值单（type=recharge，不挂订单），渠道是对公转账或 USDT（审批中心「线下入款」那两种）；
//   - 客户没上传付款凭证（callback_data.voucher_url 为空）——传了凭证的等财务通过或驳回，不替财务做决定；
//   - 审批中心没开始审（没有审批进度）；
//   - 创建超过 OfflineRechargeExpireDays 天。
//
// 关闭和超时关闭同一句（closePendingPayments），钱没到账，余额、流水都不动；不写 reject_reason（不是驳回）。
// 关掉以后 USDT 链上监听真到账了照常入账（handleGatewayPaid：已关闭的充值单当待支付处理）；对公转账客户事后才转账的，
// 要客户重新发起或财务调账（与驳回后又转账一样）。
func closeStaleOfflineRecharges(ctx context.Context) int64 {
	days := OfflineRechargeExpireDays(ctx)
	if days <= 0 {
		return 0
	}
	n, err := closePendingPayments(ctx,
		`type = 'recharge' AND COALESCE(related_type, '') <> 'order'
		   AND payment_method IN ('offline', 'usdt')
		   AND COALESCE(callback_data->>'voucher_url', '') = ''
		   AND NOT EXISTS (SELECT 1 FROM approval_progress ap WHERE ap.biz_type = 'offline_payment' AND ap.biz_id = payments.id)
		   AND created_at < NOW() - ($5 || ' days')::interval`,
		fmt.Sprintf("[%d 天内没有上传付款凭证，自动关闭]", days), "", strconv.Itoa(days))
	if err != nil {
		hlog.CtxErrorf(ctx, "close stale offline recharges failed: %v", err)
		return 0
	}
	return n
}

// ClosePendingPayment 关闭指定的一张待支付单（审批中心驳回「线下入款」用）。
//
// 与超时关闭（ClosePendingPayments）走同一句状态变更：只动 status=0 的行、幂等，
// 已支付 / 已退款的绝不碰。只关支付单、不动订单：挂订单的支付单关掉后订单仍是待支付，
// 客户可以重新发起付款，到期由 CancelExpiredOrders 取消——与网关支付单关闭后的表现一致。
// remark 非空时追加到支付单备注末尾（内部用，可以带操作人）；rejectReason 非空时写进
// extra.reject_reason（给客户看的驳回原因本身，客户端支付记录接口的 reject_reason 字段读它）。
// 返回是否真的关掉了这一张（已经不是待支付时为 false）。
func ClosePendingPayment(ctx context.Context, paymentID int64, remark, rejectReason string) (bool, error) {
	n, err := closePendingPayments(ctx, `id = $5`, remark, rejectReason, paymentID)
	return n == 1, err
}

// closePendingPayments 待支付(0) → 已关闭(3) 的那一句 UPDATE。cond 里的参数从 $5 起
// （$1 已关闭、$2 待支付、$3 备注后缀、$4 驳回原因；两者为空时分别不动 remark / extra）。
func closePendingPayments(ctx context.Context, cond, remark, rejectReason string, args ...any) (int64, error) {
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE payments
		 SET status = $1,
		     remark = CASE WHEN $3::text = '' THEN remark ELSE COALESCE(NULLIF(remark, ''), '') || $3::text END,
		     extra = CASE WHEN $4::text = '' THEN extra
		                  ELSE COALESCE(extra, '{}'::jsonb) || jsonb_build_object('reject_reason', $4::text) END,
		     updated_at = NOW()
		 WHERE status = $2
		   AND `+cond,
		append([]any{paymentStatusClosed, paymentStatusPending, remark, rejectReason}, args...)...)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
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
