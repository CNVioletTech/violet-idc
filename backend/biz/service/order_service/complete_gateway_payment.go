package order_service

import (
	"context"
	"fmt"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/mq"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 订单状态（orders.status）：0 待支付 / 1 已支付。
// 事务里要按这两个值做条件更新，不能散落魔法数字。
const (
	orderStatusPending int16 = 0
	orderStatusPaid    int16 = 1
)

// CompleteGatewayPayment 网关回调驱动的订单支付完成入口 (architecture §5.1)。
// 由 payment_service 在支付宝等异步网关验签通过后调用：
// (核销优惠券 + MarkPaid 同事务) → 发布 order.paid → (Noop MQ 时) 同步内联开通。
//
// 幂等：订单已是已支付状态时直接返回 nil，且**不重跑**后续联动。
func CompleteGatewayPayment(ctx context.Context, orderID int64, payMethod, amount string) error {
	s := Get()
	current := s.orderRepo.FindByID(ctx, orderID)
	if current == nil {
		return fmt.Errorf("order %d not found", orderID)
	}
	if current.Status == 1 {
		return nil // 已支付（重复回调），幂等跳过
	}
	if current.Status != 0 {
		return fmt.Errorf("order %d invalid status %d for gateway payment", orderID, current.Status)
	}

	// 券核销与订单置已支付**同一事务**（对齐 pay_order.go payByBalance）。
	//
	// 拆成两步时无论谁在前都漏：核销在后 → 订单已是"已支付"、券没核销掉，
	// 同一张券挂到 N 张待支付订单上，每一张网关支付都按折后价完成，
	// 券被用了 N 次、钱少收 N-1 次；核销在前 → 核销成功但 MarkPaid 失败/进程挂掉，
	// 券被扣了、订单还在待支付，用户既付了钱又丢了券。
	//
	// 现在两条 UPDATE 在一个事务里，且都按 RowsAffected 判定：
	//   - 核销 SQL 认 `status=1 未过期` 或 `status=2 且 order_id 是本单`（同单幂等），
	//     命中 0 行 = 券被别的订单占了/已过期，整笔回滚，订单保持待支付并告警，
	//     由人工按实收金额处置，而不是白送折扣；
	//   - 订单 UPDATE 带 status=0 守卫，并发回调只有一条能成。
	alreadyPaid, err := markPaidWithCoupon(ctx, current.Id, int64(current.CouponId),
		string(current.DiscountAmount), payMethod, amount)
	if err != nil {
		return err
	}
	if alreadyPaid {
		// 并发的另一条回调（网关重推 / AdminSyncPayment 补单）已经把这单办完了。
		// 必须在这里返回：下面的 AccrueSpent 不幂等，跟着跑一遍就是会员累计消费
		// 凭空多出一笔订单的金额，等级被刷上去。
		hlog.CtxInfof(ctx, "CompleteGatewayPayment: order %d 已由并发回调完成，跳过后续联动", current.Id)
		return nil
	}

	// 未投递到 MQ（关闭或发布失败）时无订阅者消费，同步内联开通兜底。
	delivered := publishOrderEvent(ctx, mq.SubjectOrderPaid, current, payMethod)
	// 客户通知：支付成功（站内信 + 已配置的邮件/短信模板）
	notify_service.NotifyOrderPaid(ctx, current, payMethod)
	// 会员消费累计 / 返佣按整单应付算：组合支付时网关回调的 amount 只是差额，
	// 余额抵扣那部分在 holdBalanceForOrder 里没有累计过。
	// 推广返佣：被推荐人订单记佣（待结算）。商业版功能，见 commercial_pro.go
	accrueAfterPaid(ctx, current.TenantId, current.Id, current.PayableAmount)
	if !delivered {
		if err := service_instance_service.ProvisionFromOrder(ctx, current.Id); err != nil {
			hlog.CtxErrorf(ctx, "CompleteGatewayPayment: inline provision failed order_id=%d: %v", current.Id, err)
		}
	}
	hlog.CtxInfof(ctx, "CompleteGatewayPayment: order_no=%s method=%s amount=%s", current.OrderNo, payMethod, amount)
	return nil
}

// markPaidWithCoupon 在一个事务里完成「核销优惠券 + 订单置已支付」。
//
// 订单行先 SELECT ... FOR UPDATE 锁住并复查状态：并发回调（支付宝重推 +
// AdminSyncPayment 补单同时到）在这里串行化，第二条看到 status=1 直接
// 当幂等成功返回，不会重复触发下游的开通/记佣/会员累计。
// 返回 alreadyPaid=true 表示这单已被并发的另一条回调办完，本次什么都没做 ——
// 调用方据此**跳过**后续联动（AccrueSpent 不幂等，跑两遍就多记一笔消费）。
func markPaidWithCoupon(ctx context.Context, orderID, couponID int64,
	discount, payMethod, amount string) (bool, error) {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("order %d begin tx: %w", orderID, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交后回滚是空操作

	var status int16
	if err := tx.QueryRow(ctx,
		`SELECT status FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&status); err != nil {
		return false, fmt.Errorf("order %d lock failed: %w", orderID, err)
	}
	if status == orderStatusPaid {
		return true, nil // 已被并发回调处理完，幂等
	}
	if status != orderStatusPending {
		return false, fmt.Errorf("order %d invalid status %d for gateway payment", orderID, status)
	}

	if couponID > 0 {
		tag, err := tx.Exec(ctx, repo.RedeemCouponSQL, couponID, orderID, discount)
		if err != nil {
			return false, fmt.Errorf("order %d coupon %d redeem failed: %w", orderID, couponID, err)
		}
		if tag.RowsAffected() != 1 {
			alert.Moneyf(ctx, alert.ScenarioCouponRedeemFailed,
				"order_id=%d coupon_id=%d 券核销失败(已被其它订单占用/已过期)，订单不置为已支付",
				orderID, couponID)
			return false, fmt.Errorf("order %d coupon %d redeem failed", orderID, couponID)
		}
	}

	// 与 repo.MarkPaid 同一套条件（含未过期守卫）：网关回调到达时订单可能刚被
	// 超时任务取消，那种情况下不能悄悄改回已支付。
	//
	// 再加一道"累计已付不得超过应付"：网关这次收的钱应当恰好等于订单还差的部分
	// （PayOrder 在锁内按 payable - paid 建单）。超了说明有一张按旧差额建出来的
	// 支付单被付掉了——那是资损，不能静默落库、照常开通，要拦下来交人工。
	tag, err := tx.Exec(ctx,
		`UPDATE orders SET status = $2, paid_at = NOW(),
		        paid_amount = COALESCE(paid_amount, 0) + $3::numeric,
		        payment_method = CASE WHEN COALESCE(paid_amount, 0) > 0 THEN 'balance+' || $4 ELSE $4 END,
		        updated_at = NOW()
		 WHERE id = $1 AND status = $5 AND (expires_at IS NULL OR expires_at > NOW())
		   AND COALESCE(paid_amount, 0) + $3::numeric <= payable_amount`,
		orderID, orderStatusPaid, amount, payMethod, orderStatusPending)
	if err != nil {
		return false, fmt.Errorf("order %d mark paid failed: %w", orderID, err)
	}
	if tag.RowsAffected() != 1 {
		var payable, paid string
		var expired bool
		_ = tx.QueryRow(ctx,
			`SELECT payable_amount::numeric::text, COALESCE(paid_amount,0)::numeric::text,
			        (expires_at IS NOT NULL AND expires_at <= NOW())
			 FROM orders WHERE id = $1`, orderID).Scan(&payable, &paid, &expired)
		if !expired && money.Parse(paid).Add(money.Parse(amount)).GreaterThan(money.Parse(payable)) {
			alert.Moneyf(ctx, alert.ScenarioGatewayOrderFailed,
				"order_id=%d 网关收款 %s 加上已付 %s 超过应付 %s，疑似重复收款，订单未置为已支付，请人工核对退款",
				orderID, amount, paid, payable)
			return false, fmt.Errorf("order %d overpaid: paid %s + %s > payable %s", orderID, paid, amount, payable)
		}
		return false, fmt.Errorf("order %d mark paid failed (expired=%v)", orderID, expired)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("order %d commit failed: %w", orderID, err)
	}
	return false, nil
}
