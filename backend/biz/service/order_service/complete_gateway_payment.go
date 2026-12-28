package order_service

import (
	"context"
	"fmt"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 订单状态（orders.status）：0 待支付 / 1 已支付。
// 事务里要按这两个值做条件更新，不能散落魔法数字。
const (
	orderStatusPending int16 = 0
	orderStatusPaid    int16 = 1
)

// CompleteGatewayPayment 不经支付单直接把一笔网关收款记到订单上（测试和内部补偿用；网关回调走
// payment_service.handleGatewayPaid → ApplyGatewayMoneyTx，在锁住支付单的同一个事务里处理）。
//
// 规则和回调完全一样（见 ApplyGatewayMoneyTx）。订单已是已支付状态时返回 nil、不重跑后续联动；
// 这笔钱因为别的原因没算进订单（金额对不上、订单已取消……）时返回 error。
func CompleteGatewayPayment(ctx context.Context, orderID int64, payMethod, amount string) error {
	m := GatewayMoney{OrderID: orderID, Method: payMethod, Amount: amount}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("order %d begin tx: %w", orderID, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交后回滚是空操作
	if err := lockOrderPayments(ctx, tx, orderID); err != nil {
		return fmt.Errorf("order %d lock payments: %w", orderID, err)
	}
	d, err := ApplyGatewayMoneyTx(ctx, tx, m)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("order %d commit failed: %w", orderID, err)
	}
	AfterGatewayMoney(ctx, m, d)
	if !d.Applied && d.Reason != DupReasonOrderPaid {
		return fmt.Errorf("order %d: 网关收款 %s 没算进订单：%s", orderID, amount, d.Why)
	}
	return nil
}

// 一笔收到的订单款没算进订单的原因（写进 payments.extra.duplicate_reason，2.6.3.1 复核 P0-1）。
const (
	DupReasonOrderPaid      = "order_paid"      // 订单已由别的支付单付清：重复收款
	DupReasonOrderClosed    = "order_closed"    // 订单已取消 / 已退款 / 已关闭
	DupReasonAmountMismatch = "amount_mismatch" // 金额既不是订单还差的，也不是整单应付
	DupReasonCouponFailed   = "coupon_failed"   // 订单用的优惠券核销不了（已过期 / 被别的订单用掉）
	// DupReasonInstanceChanged 续费单、升配单开好以后机器变了（升了配、续了费、已到期……），不能再按旧价办
	DupReasonInstanceChanged = "instance_changed"
)

// changeRefused 续费单、升配单付款前核对没过（值是错误码，见 service_instance_service.CheckChangeOrder）。
type changeRefused int

func (r changeRefused) Error() string {
	return fmt.Sprintf("change order refused, code=%d", int(r))
}

// whyInstanceChanged 机器变了、这笔钱没算进订单的原因（写进支付单备注和运营提醒）。
func whyInstanceChanged(rc int) string {
	switch rc {
	case code.UpgradeNeedsRenew:
		return "升配单付款时机器已经到期"
	case code.UpgradeNotAllowed, code.ServiceInstanceTerminated, code.ServiceInstanceNotFound:
		return "付款时机器已经停用或终止"
	case code.MailOrderOutdated:
		return "这张单开好以后邮箱的用户数、版本或到期日变了，不能再按原价办"
	case code.MailChangeInProgress:
		return "同一个邮箱刚付过的另一张续费、加用户或升级单还没办完，这张单的价钱已经不准"
	case code.MailExpired, code.MailStatusInvalid, code.MailNotFound:
		return "付款时邮箱已经到期或停用"
	}
	return "这张单开好以后机器的配置、价格或到期日变了，不能再按原价办"
}

// GatewayMoney 收到的一笔订单款：落在哪张支付单上、哪个渠道、多少（本位币）。
type GatewayMoney struct {
	OrderID   int64
	PaymentNo string // 只有测试会传空：那时不在支付单上打标记
	Method    string
	Amount    string
}

// GatewayDisposition 这笔钱的去向（ApplyGatewayMoneyTx 的结果）。
type GatewayDisposition struct {
	Applied      bool   // 算进了订单、订单因此付清
	ReleasedHeld string // 整单付清时退回余额的组合支付冻结部分；没有为空
	Reason       string // 没算进订单的原因（DupReason*）
	Why          string // 给人看的原因
	PaidBy       string // 订单已付清时，付清它的支付单号（顿号分隔）
	OrderNo      string
}

// ApplyGatewayMoneyTx 网关（或人工确认）已经收到的一笔订单款，在调用方的事务里定去向（2.6.3.1 复核 P0-1 / P1-2）。
//
// 原则：收到的每一笔钱要么算进订单、要么标成「没算进订单」（payments.extra.duplicate_of / duplicate_reason），
// 并且能在系统里走退款、退款不改订单状态、不停机——不再有「支付单成功、订单待支付、谁也处理不了」的钱。
//
// 调用方必须已经锁住本单名下全部支付单（lockOrderPayments，按 id 排序）并把这张支付单置成成功；这里再锁订单行
// （加锁顺序与取消 / 超时 / 改价 / 组合支付回退一致：payments → orders → asset_accounts）：
//   - 订单已付清：重复收款，不算进订单；
//   - 订单已取消 / 已退款 / 已关闭：不算进订单（钱该退给客户）；
//   - 续费单、升配单开好以后机器变了的：不算进订单（按旧价办就少收了）；
//   - 订单待支付、金额正好是还差的：入账（核销券 + 置已支付），本单其余待支付单关掉；
//   - 订单待支付、先冻了一部分余额（组合支付）、金额正好是整单应付：客户在整单金额的旧单上付了全款，
//     冻结的余额退回去，订单由这笔付清（原来 30+88>88 被当成超收拒掉，订单卡死、余额冻住）；
//   - 其余（金额对不上）：不算进订单。
//
// 订单待支付但已过期、超时任务还没取消它时照常入账：码只会在订单没过期时发出去，钱到了说明客户是在有效期里付的。
// 「没算进订单」的情况只在支付单上打标记，告警和运营提醒由 AfterGatewayMoney 在提交以后发。
func ApplyGatewayMoneyTx(ctx context.Context, tx pgx.Tx, m GatewayMoney) (*GatewayDisposition, error) {
	var (
		d                       = &GatewayDisposition{}
		status                  int16
		payable, paid, discount string
		couponID                int64
	)
	if err := tx.QueryRow(ctx, `
		SELECT order_no, status, payable_amount::numeric::text, COALESCE(paid_amount, 0)::numeric::text,
		       COALESCE(coupon_id, 0), COALESCE(discount_amount, 0)::numeric::text
		FROM orders WHERE id = $1 FOR UPDATE`, m.OrderID).Scan(&d.OrderNo, &status, &payable, &paid, &couponID, &discount); err != nil {
		return nil, fmt.Errorf("order %d lock failed: %w", m.OrderID, err)
	}
	amount := money.Normalize(m.Amount)
	remaining := money.SubFloor0(payable, paid)
	switch {
	case status == orderStatusPaid:
		return d, markUnapplied(ctx, tx, m, d, DupReasonOrderPaid, "")
	case status != orderStatusPending:
		return d, markUnapplied(ctx, tx, m, d, DupReasonOrderClosed, "订单"+orderStatusWord(status))
	}
	// 续费单、升配单：码发出去以后机器变了的（service_instance_service/change_guard.go），按旧价办就少收了，不算进订单。
	// 没查成的整个回滚，等渠道重推
	switch rc := service_instance_service.CheckChangeOrder(ctx, tx, m.OrderID); rc {
	case code.Success:
	case code.SystemError:
		return nil, fmt.Errorf("order %d check change items failed", m.OrderID)
	default:
		return d, markUnapplied(ctx, tx, m, d, DupReasonInstanceChanged, whyInstanceChanged(rc))
	}
	switch {
	case money.Cmp(amount, remaining) == 0:
		return d, applyToOrder(ctx, tx, m, d, couponID, discount, false)
	case money.IsPositive(paid) && money.Cmp(amount, payable) == 0:
		return d, applyToOrder(ctx, tx, m, d, couponID, discount, true)
	default:
		return d, markUnapplied(ctx, tx, m, d, DupReasonAmountMismatch,
			fmt.Sprintf("金额 %s 既不是订单还差的 %s，也不是整单应付的 %s", amount, remaining, money.Normalize(payable)))
	}
}

// applyToOrder 把这笔钱算进订单：核销券、（整单付清时先退回冻结的余额）、置已支付、关掉本单其余待支付单。
func applyToOrder(ctx context.Context, tx pgx.Tx, m GatewayMoney, d *GatewayDisposition, couponID int64, discount string, releaseHeld bool) error {
	if !releaseHeld {
		if ok, err := redeemOrderCoupon(ctx, tx, m.OrderID, couponID, discount); err != nil {
			return err
		} else if !ok {
			return markUnapplied(ctx, tx, m, d, DupReasonCouponFailed, msgCouponGone)
		}
	} else {
		// 整单付清、先退回冻结的余额：核销券和退余额放在同一个保存点里（第二轮复核 P2-5，原来券在保存点外先核销，
		// 退余额失败、这笔记成没算进订单时券却已经「已用」，订单之后取消也不退券）。任何一步不成就整段撤回，这笔记成没算进订单交人工。
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		ok, err := redeemOrderCoupon(ctx, sp, m.OrderID, couponID, discount)
		if err != nil {
			_ = sp.Rollback(ctx)
			return err
		}
		if !ok {
			_ = sp.Rollback(ctx)
			return markUnapplied(ctx, tx, m, d, DupReasonCouponFailed, msgCouponGone)
		}
		// 退完 paid_amount 不归零（抵扣流水对不上）就整段撤回，这笔记成金额对不上交人工，不能多记
		released, err := releaseHeldBalanceFor(ctx, sp, m.OrderID, heldReleaseFullyPaid)
		if err != nil {
			_ = sp.Rollback(ctx)
			return err
		}
		var left string
		if err := sp.QueryRow(ctx, `SELECT COALESCE(paid_amount, 0)::numeric::text FROM orders WHERE id = $1`, m.OrderID).Scan(&left); err != nil {
			_ = sp.Rollback(ctx)
			return err
		}
		if money.IsPositive(left) {
			_ = sp.Rollback(ctx)
			alert.Moneyf(ctx, alert.ScenarioGatewayOrderFailed,
				"order_id=%d 网关收了整单 %s，但订单上冻结的余额退不干净（还剩 %s），这笔没算进订单，请人工核对", m.OrderID, m.Amount, left)
			return markUnapplied(ctx, tx, m, d, DupReasonAmountMismatch, "收到的是整单金额，但订单上先冻结的余额没法自动退回")
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
		d.ReleasedHeld = released
	}
	tag, err := tx.Exec(ctx,
		`UPDATE orders SET status = $2, paid_at = NOW(),
		        paid_amount = COALESCE(paid_amount, 0) + $3::numeric,
		        payment_method = CASE WHEN COALESCE(paid_amount, 0) > 0 THEN 'balance+' || $4 ELSE $4 END,
		        updated_at = NOW()
		 WHERE id = $1 AND status = $5`,
		m.OrderID, orderStatusPaid, money.Normalize(m.Amount), m.Method, orderStatusPending)
	if err != nil {
		return fmt.Errorf("order %d mark paid failed: %w", m.OrderID, err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("order %d mark paid: 0 rows", m.OrderID)
	}
	// 订单付清了：本单别的还开着的收款口子关掉，免得客户再付一次。之后真有人在关掉的单上付了，
	// 回调落到这里会记成重复收款并提醒管理员。
	if _, err := tx.Exec(ctx, `
		UPDATE payments SET status = $3, remark = COALESCE(NULLIF(remark, ''), '') || $4::text, updated_at = NOW()
		WHERE related_type = 'order' AND related_id = $1 AND payment_no <> $2 AND status = 0`,
		m.OrderID, m.PaymentNo, paymentStatusClosed, remarkClosedPaidByOther); err != nil {
		return fmt.Errorf("order %d close other pending payments: %w", m.OrderID, err)
	}
	d.Applied = true
	return nil
}

// msgCouponGone 订单用的券核销不了时，这笔钱没算进订单的原因。
const msgCouponGone = "订单优惠券无法核销（已失效或已被其他订单使用）"

// redeemOrderCoupon 核销订单用的券（没用券直接回 true）。券核销与订单置已支付同一事务（对齐 payByBalance）：核销 SQL 认
// 「status=1 未过期」或「status=2 且 order_id 是本单」（同单幂等）；命中 0 行（回 false）= 券被别的订单占了 / 已过期——
// 这笔钱按折后价付的，不能当整单收，调用方记成没算进订单、交人工。
func redeemOrderCoupon(ctx context.Context, tx pgx.Tx, orderID, couponID int64, discount string) (bool, error) {
	if couponID <= 0 {
		return true, nil
	}
	tag, err := tx.Exec(ctx, repo.RedeemCouponSQL, couponID, orderID, discount)
	if err != nil {
		return false, fmt.Errorf("order %d coupon %d redeem failed: %w", orderID, couponID, err)
	}
	return tag.RowsAffected() == 1, nil
}

// markUnapplied 这笔钱不算进订单：在支付单上标 extra.duplicate_of（订单已付清时是付清它的支付单号，否则为空串）、
// duplicate_reason、duplicate_at，备注写明原因。退款审批据此只退这笔钱、不改订单状态、不停机；
// 订单待支付时也能对它申请退款（repo.CreateRefund）；取消 / 超时判断「有没有外部渠道收款」时不算它。
func markUnapplied(ctx context.Context, tx pgx.Tx, m GatewayMoney, d *GatewayDisposition, reason, why string) error {
	d.Reason = reason
	if reason == DupReasonOrderPaid {
		_ = tx.QueryRow(ctx, `
			SELECT COALESCE(string_agg(payment_no, '、' ORDER BY id), '') FROM (
				SELECT id, payment_no FROM payments
				WHERE related_type = 'order' AND related_id = $1 AND status = 1 AND payment_no <> $2
				  AND NOT (COALESCE(extra, '{}'::jsonb) ? 'duplicate_of')
				ORDER BY id LIMIT 5) t`, m.OrderID, m.PaymentNo).Scan(&d.PaidBy)
		paidBy := d.PaidBy
		if paidBy == "" {
			paidBy = "其他方式"
		}
		why = "订单已由 " + paidBy + " 付清"
	}
	d.Why = why
	if m.PaymentNo == "" {
		return nil
	}
	remark := "[收款没算进订单：" + why + "，这笔待退款]"
	if reason == DupReasonOrderPaid {
		remark = "[重复收款：" + why + "，这笔待退款]"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE payments
		SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object(
		        'duplicate_of', $2::text, 'duplicate_reason', $3::text, 'duplicate_at', NOW()),
		    remark = COALESCE(NULLIF(remark, ''), '') || $4::text,
		    updated_at = NOW()
		WHERE payment_no = $1 AND NOT (COALESCE(extra, '{}'::jsonb) ? 'duplicate_of')`,
		m.PaymentNo, d.PaidBy, reason, remark); err != nil {
		return fmt.Errorf("payment %s mark unapplied: %w", m.PaymentNo, err)
	}
	return nil
}

// AfterGatewayMoney ApplyGatewayMoneyTx 的事务提交以后：算进了订单就跑付清联动（发 order.paid、通知客户、会员累计 / 返佣、
// 没投递到 MQ 时内联开通）；没算进订单就发 MONEY-ALERT（场景 duplicate_payment）和运营提醒 pay.duplicate，管理员核对后退款。
func AfterGatewayMoney(ctx context.Context, m GatewayMoney, d *GatewayDisposition) {
	if d == nil {
		return
	}
	s := Get()
	if d.Applied {
		o := s.orderRepo.FindByID(ctx, m.OrderID)
		if o == nil {
			hlog.CtxErrorf(ctx, "AfterGatewayMoney: order %d not found after paid", m.OrderID)
			return
		}
		if d.ReleasedHeld != "" {
			hlog.CtxWarnf(ctx, "AfterGatewayMoney: order_no=%s 由 %s 收到整单 %s，先冻结的余额 %s 已退回", o.OrderNo, m.Method, m.Amount, d.ReleasedHeld)
		}
		// 会员消费累计 / 返佣按整单应付算（afterOrderPaid 里），组合支付时网关回调的 amount 只是差额
		s.afterOrderPaid(ctx, o, m.Method)
		hlog.CtxInfof(ctx, "CompleteGatewayPayment: order_no=%s method=%s amount=%s payment_no=%s", o.OrderNo, m.Method, m.Amount, m.PaymentNo)
		return
	}
	amount := money.Normalize(m.Amount)
	alert.Moneyf(ctx, alert.ScenarioDuplicatePayment,
		"order_no=%s order_id=%d 收款没算进订单（%s）：支付单 %s（渠道 %s）收到 %s；已记为收到，请核对后给客户退款",
		d.OrderNo, m.OrderID, d.Why, m.PaymentNo, m.Method, amount)
	subject := "收款待核对：订单 " + d.OrderNo + " 的支付单 " + m.PaymentNo + " 收到 " + amount + "，没算进订单"
	detail := fmt.Sprintf("订单 %s 的支付单 %s（%s）收到了 %s，%s，所以没有算进订单。这笔已记为收到（支付单显示成功、备注写明了原因）。",
		d.OrderNo, m.PaymentNo, m.Method, amount, d.Why)
	if d.Reason == DupReasonOrderPaid {
		subject = "重复收款：订单 " + d.OrderNo + " 多收到一笔 " + amount
		paidBy := "其他方式"
		if d.PaidBy != "" {
			paidBy = "支付单 " + d.PaidBy + " "
		}
		detail = fmt.Sprintf("订单 %s 已由%s付清，支付单 %s（%s）又收到 %s。这笔已记为收到（支付单显示成功，备注为「重复收款」），没有算进订单。",
			d.OrderNo, paidBy, m.PaymentNo, m.Method, amount)
	}
	notify_service.NotifyOps(ctx, notify_service.EventPayDuplicate, subject,
		detail+"\n请先核对支付渠道后台的到账，再给客户退回这一笔：在后台「支付记录」里对这张支付单点「退回多收的钱」，再到「审批中心」通过即可"+
			"（订单还没付清也能退）。只退这一笔，订单状态不会变，机器也不会停。",
		map[string]string{
			"order_no": d.OrderNo, "payment_no": m.PaymentNo, "other_payment_no": d.PaidBy,
			"amount": amount, "pay_method": m.Method, "detail": detail,
		})
}

// orderStatusWord 订单状态的中文（给运营提醒用）。
func orderStatusWord(st int16) string {
	switch st {
	case 2:
		return "已取消"
	case 3:
		return "已退款"
	case 4:
		return "已关闭"
	}
	return fmt.Sprintf("状态是 %d", st)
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
	if rc := service_instance_service.CheckChangeOrder(ctx, tx, orderID); rc != code.Success {
		return false, changeRefused(rc)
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
