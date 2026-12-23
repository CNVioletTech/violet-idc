package payment_service

// 一笔退款对它那张订单意味着什么：算不算全额退款、优惠券退不退、名下的机器要不要终止、还有哪些事要管理员自己定。
// 审批通过（客户申请、审批中心）和系统自动退款都走这里，审批之前的预告（RefundNotices）也用同一段判断。
//
//   - 全额退款按**整张订单**算：这张订单各支付单已退的合计 ≥ 订单实付。组合支付只退其中一笔不算；
//   - 只有新购单全额退款才终止机器。续费单、升降配单只退钱：到期日、规格都不自动往回改，告诉管理员；
//   - 全额退款以后，用掉的优惠券没过期就退回来；部分退款不退。每张订单各退一次：退回来以后又用在别的订单上，
//     那张订单也全额退款、券没过期，就再退一次；
//   - 新购单退了，机器也不一定终止：已经过户给别人的、后来又续过费、升过配、付过账单还没退的，留着并告诉管理员
//     （误删的机器找不回来，2026-12-22 定）。

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// 退款以后订单、机器这边的提示（机制见 refund_notice.go）。
const (
	NoticeOrderPartial         = "order_partial"          // 组合支付只退完了其中一笔，整单还没退完（vars：paid、refunded）
	NoticeRenewKept            = "renew_kept"             // 退的是续费单，到期日没减（vars：instance、expires）
	NoticeRenewUpstreamPending = "renew_upstream_pending" // 同上，而且上游还没续、到时会自动去续（多一个 held_from）
	NoticeSpecKept             = "spec_kept"              // 退的是升降配单，规格没改回去（vars：instance）
	NoticeInstanceTransferred  = "instance_transferred"   // 机器已经不在这个客户名下，没动（vars：instance）
	NoticeInstanceKept         = "instance_kept"          // 机器还有别的有效付款，没终止（vars：instance、orders）
	NoticeInstanceUnpaid       = "instance_unpaid"        // 机器名下已经没有有效订单了，但还在运行（vars：instance）
	NoticeCouponReturned       = "coupon_returned"        // 优惠券退回给客户（vars：code）
	NoticeCouponExpired        = "coupon_expired"         // 优惠券过期了，不退（vars：code）
)

// quietNotices 只是说明、不用管理员做什么的提示：只有这些时不发运营提醒。
var quietNotices = map[string]bool{NoticeOrderPartial: true, NoticeCouponReturned: true, NoticeCouponExpired: true}

// orderExtraCouponReturned orders.extra 的键：这张订单全额退款时退回过优惠券（值是退回的时间）。同一张订单只退一次，靠它认。
const orderExtraCouponReturned = "coupon_returned"

// orderRefundPlan 见文件开头。
type orderRefundPlan struct {
	orderID, tenantID int64
	paid, refunded    decimal.Decimal // 订单实付、各支付单合计已退（不含没算进订单的那些收款）
	full              bool
	coupon            int64   // 要退回的优惠券，0 = 没有
	terminate         []int64 // 要终止的机器
	notices           []RefundNotice
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// planOrderRefund 算订单 orderID 的退款计划。upcoming 是还没退出去、当成已经退了来算的钱（预告用，其余传 0）。
// auto：系统自动退款，退的是订单里没办成的某一部分；同一张订单里没花钱的机器不因为它退完了就终止。
func planOrderRefund(ctx context.Context, q querier, orderID int64, upcoming decimal.Decimal, auto bool) (*orderRefundPlan, error) {
	p := &orderRefundPlan{orderID: orderID}
	var paid, refunded string
	var provisioned bool
	// 实付取「订单上记的」和「算进订单的支付单合计」里大的那个：2.6.3.1 以前同一张订单付了两次的，两张支付单都是成功、
	// 没有 duplicate_of 标记，订单上只记了一份，只看订单会把退掉多收的那份当成整单退完、把机器终止。
	// 组合支付冻过又退回客户的余额，那张余额支付单也是「已退款」、但没有退款记录：订单没收到这笔钱，不算。
	if err := q.QueryRow(ctx, `
		SELECT o.tenant_id,
		       GREATEST(COALESCE(o.paid_amount, 0), COALESCE(
		                (SELECT SUM(p.amount) FROM payments p WHERE p.related_type = 'order' AND p.related_id = o.id AND p.type = 'pay'
		                    AND (p.status = 1 OR (p.status = 4 AND EXISTS (SELECT 1 FROM refunds r0 WHERE r0.payment_id = p.id AND r0.status = $2)))
		                    AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of')), 0))::numeric::text,
		       COALESCE((SELECT SUM(r.amount) FROM refunds r JOIN payments p ON p.id = r.payment_id
		                  WHERE p.related_type = 'order' AND p.related_id = o.id AND r.status = $2
		                    AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of')), 0)::numeric::text,
		       COALESCE(o.extra->>'provisioned_at', '') <> ''
		  FROM orders o WHERE o.id = $1`, orderID, refundStatusSuccessValue).
		Scan(&p.tenantID, &paid, &refunded, &provisioned); err != nil {
		return nil, err
	}
	p.paid, p.refunded = money.Parse(paid), money.Parse(refunded).Add(upcoming)
	p.full = p.paid.IsPositive() && !p.refunded.LessThan(p.paid)
	if !p.full {
		return p, nil // 没退完，客户还在用剩下的那部分
	}
	if err := p.planCoupon(ctx, q); err != nil {
		return nil, err
	}
	if !provisioned {
		return p, nil // 没开通过，没有机器可动
	}
	rows, err := q.Query(ctx, `
		SELECT si.id, COALESCE(NULLIF(si.name, ''), si.identifier, ''), si.expires_at, si.tenant_id, si.extra, it.is_new, it.kind,
		       COALESCE((SELECT string_agg(DISTINCT o2.order_no, '、') FROM order_items oi2 JOIN orders o2 ON o2.id = oi2.order_id
		                  WHERE oi2.service_instance_id = si.id AND o2.id <> $1 AND o2.tenant_id = si.tenant_id
		                    AND o2.status = 1 AND o2.paid_amount > 0), ''),
		       COALESCE((SELECT string_agg('账单 ' || x.invoice_no, '、' ORDER BY x.id DESC)
		                   FROM (SELECT i.id, i.invoice_no FROM invoices i
		                          WHERE i.tenant_id = si.tenant_id AND i.status = 1 AND i.paid_amount > 0
		                            AND EXISTS (SELECT 1 FROM invoice_items ii WHERE ii.invoice_id = i.id AND ii.service_instance_id = si.id AND ii.amount > 0)
		                          ORDER BY i.id DESC LIMIT 3) x), ''),
		       EXISTS (SELECT 1 FROM transaction_records tr
		                WHERE tr.related_type = 'renewal' AND tr.related_id = si.id AND tr.tenant_id = si.tenant_id),
		       EXISTS (SELECT 1 FROM order_items oi3 JOIN orders o3 ON o3.id = oi3.order_id
		                WHERE oi3.service_instance_id = si.id AND o3.id <> $1 AND COALESCE(oi3.type, '') IN ('', 'new') AND o3.status = $2)
		  FROM (SELECT service_instance_id, BOOL_OR(COALESCE(type, '') IN ('', 'new')) AS is_new, MAX(type) AS kind
		          FROM order_items WHERE order_id = $1 AND service_instance_id IS NOT NULL AND (NOT $3::boolean OR amount > 0)
		         GROUP BY service_instance_id) it
		  JOIN service_instances si ON si.id = it.service_instance_id
		 WHERE si.deleted_at IS NULL AND si.status <> 4
		 ORDER BY si.id`, orderID, orderStatusRefunded, auto)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, tenantID               int64
			name, kind, others, bills  string
			expires                    *time.Time
			extra                      map[string]any
			isNew, autoRenewed, newOff bool
		)
		if err := rows.Scan(&id, &name, &expires, &tenantID, &extra, &isNew, &kind, &others, &bills, &autoRenewed, &newOff); err != nil {
			return nil, err
		}
		vars := map[string]string{"instance": strings.TrimSpace(name + " #" + strconv.FormatInt(id, 10))}
		add := func(key string) { p.notices = append(p.notices, RefundNotice{Key: key, Vars: vars}) }
		if bills != "" { // 后付费的月账单、手工出的账单，只列最近 3 张
			others = strings.TrimPrefix(others+"、"+bills, "、")
		}
		if autoRenewed {
			others = strings.TrimPrefix(others+"、自动续费", "、")
		}
		switch {
		case tenantID != p.tenantID:
			add(NoticeInstanceTransferred)
		case isNew && others == "":
			p.terminate = append(p.terminate, id)
		case isNew:
			vars["orders"] = others
			add(NoticeInstanceKept)
		default:
			if kind == "renew" {
				vars["expires"] = dayOf(expires)
				if held := heldUpstream(extra, expires); !held.IsZero() {
					vars["held_from"] = dayOf(&held)
					add(NoticeRenewUpstreamPending)
				} else {
					add(NoticeRenewKept)
				}
			} else {
				add(NoticeSpecKept)
			}
			if newOff && others == "" {
				add(NoticeInstanceUnpaid)
			}
		}
	}
	return p, rows.Err()
}

// planCoupon 这张订单用掉的优惠券退不退。券被删了、作废了、不是这张订单用掉的、这张订单已经退过一次的，都当没有券，不影响退款。
func (p *orderRefundPlan) planCoupon(ctx context.Context, q querier) error {
	var id int64
	var no string
	var valid bool
	err := q.QueryRow(ctx, `
		SELECT c.id, c.code, COALESCE(c.valid_to > NOW(), false)
		  FROM orders o JOIN coupons c ON c.id = o.coupon_id AND c.status = 2 AND c.order_id = o.id
		 WHERE o.id = $1 AND NOT (COALESCE(o.extra, '{}'::jsonb) ? $2)`, p.orderID, orderExtraCouponReturned).Scan(&id, &no, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	key := NoticeCouponExpired
	if valid {
		key, p.coupon = NoticeCouponReturned, id
	}
	p.notices = append(p.notices, RefundNotice{Key: key, Vars: map[string]string{"code": no}})
	return nil
}

// returnCoupon 退回优惠券：变回可用，归下单的客户（直接填码用掉的公共券原来没有归属，不放回去给别人）。
// 和订单置「已退款」同一个事务；条件里带着「还是这张订单用掉的」，重复调用不会把别的订单正在用的券放出来。
func (p *orderRefundPlan) returnCoupon(ctx context.Context, tx pgx.Tx) error {
	tag, err := tx.Exec(ctx, `
		UPDATE coupons SET status = 1, used_at = NULL, order_id = NULL, discount_amount = NULL, tenant_id = COALESCE(tenant_id, $3)
		 WHERE id = $1 AND status = 2 AND order_id = $2 AND valid_to > NOW()`, p.coupon, p.orderID, p.tenantID)
	if err != nil || tag.RowsAffected() != 1 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object($2::text, NOW()::text) WHERE id = $1`,
		p.orderID, orderExtraCouponReturned)
	return err
}

// heldUpstream 约了降配又提前续费的机器，上游只续到了哪天、后面的到时才去续（repo/pending_defer.go）；没有这回事是零值。
func heldUpstream(extra map[string]any, expires *time.Time) time.Time {
	from, due := repo.UpstreamHeldFrom(extra)
	if from.IsZero() || expires == nil || !due.Before(*expires) {
		return time.Time{}
	}
	return due
}

func dayOf(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02")
}

// partialNotice 这张支付单退完了、整张订单还没退完。
func (p *orderRefundPlan) partialNotice() RefundNotice {
	return RefundNotice{Key: NoticeOrderPartial, Vars: map[string]string{"paid": money.Format(p.paid), "refunded": money.Format(p.refunded)}}
}

// ratio 这次退的 amount 占整张订单实付的几成，冲佣金用。实付不明时回 0（宁可不冲，也不能按整笔冲）。
func (p *orderRefundPlan) ratio(amount decimal.Decimal) decimal.Decimal {
	if !p.paid.IsPositive() {
		return decimal.Zero
	}
	return decimal.Min(amount.Div(p.paid), decimal.NewFromInt(1))
}

// settleOrderRefund 钱已经退出去以后，处理订单、优惠券和机器：整单退完的置「已退款」、退回优惠券、终止该终止的机器。
// 先锁订单行：同一张订单的两笔退款同时通过，后一笔看得到前一笔，不会两边都以为还没退完。
func settleOrderRefund(ctx context.Context, orderID int64, by string, auto bool) *orderRefundPlan {
	var p *orderRefundPlan
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM orders WHERE id = $1 FOR UPDATE`, orderID); err != nil {
			return err
		}
		var err error
		if p, err = planOrderRefund(ctx, tx, orderID, decimal.Zero, auto); err != nil || !p.full {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE orders SET status = $2, updated_at = NOW() WHERE id = $1 AND status = 1`, orderID, orderStatusRefunded); err != nil {
			return err
		}
		if p.coupon > 0 {
			return p.returnCoupon(ctx, tx)
		}
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] %s: 钱已退，订单 %d 的状态、优惠券、机器、佣金没处理成，请人工核对: %v", by, orderID, err)
		return nil
	}
	if p.full {
		hlog.CtxInfof(ctx, "%s: 订单 %d 已全额退款（实付 %s，已退 %s），终止机器 %v", by, orderID, money.Format(p.paid), money.Format(p.refunded), p.terminate)
	}
	for _, id := range p.terminate {
		terminateRefundedInstance(ctx, by, orderID, p.tenantID, id)
	}
	return p
}

// terminateRefundedInstance 终止一台机器（本地置终止 + 上游释放）。tenantID 是下单的客户：刚过户走的不动。
//
// 终止而不是暂停：全额退款意味着这笔交易整个作废，暂停只是停机、资源还占着，
// 平台仍在为它付成本。远端失败不回滚本地状态——本地计费状态机优先，
// 与 DispatchProvisioner 的既有策略一致。
func terminateRefundedInstance(ctx context.Context, by string, orderID, tenantID, siID int64) {
	si, ok := postgres.Get[entity.ServiceInstance](globals.DB.Pool, ctx,
		pgq.Select("*").From("service_instances").Where(pgq.Expr("id = ?", siID)))
	if !ok || si == nil {
		return
	}
	// 只置 status=4，不写 deleted_at：终止是业务状态不是删除，写了软删标记
	// 实例会从租户端/后台/CRM 全部消失（2026-09-13 内测反馈）。
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET status = 4, terminated_at = NOW(), termination_reason = $2,
		    updated_at = NOW()
		WHERE id = $1 AND tenant_id = $3 AND deleted_at IS NULL AND status <> 4`, siID, "退款终止", tenantID)
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] %s: 实例 %d 本地置终止失败: %v", by, siID, err)
		return
	}
	if tag.RowsAffected() != 1 {
		// 已经终止过（客户退订 / 欠费终止在前）：上游释放由那次的退订负责，不重复下发
		return
	}
	// 上游释放：失败（含渠道用不了，以前当成功）落退订任务重试约 24 小时，主机行标 terminate_failed，
	// 用尽转待人工并告警（见 SyncRemote）
	out := service_instance_service.SyncRemote(ctx, si, service_instance_service.SyncRequest{
		Verb: service_instance_service.VerbTerminate, Trigger: service_instance_service.TriggerRefund,
		Reason: "退款终止", OrderID: orderID})
	if !out.Done {
		hlog.CtxErrorf(ctx, "%s: 实例 %d 上游释放没当场完成，已转退订任务 #%d: %v", by, siID, out.TaskID, out.Err)
		return
	}
	hlog.CtxInfof(ctx, "%s: 订单 %d 的实例 %d 已终止", by, orderID, siID)
}
