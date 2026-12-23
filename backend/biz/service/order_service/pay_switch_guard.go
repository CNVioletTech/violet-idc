package order_service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 关掉本单还开着的待支付单之前，先逐张问它们自己的网关（2.6.3.1 A1，复核 P1-1 / P1-4 / P1-5）。
//
// 会关单的地方都走这里：换付款方式（别的渠道的单、同渠道要被替换的旧单）、改用余额付（含后台余额扣款、系统任务）、
// 客户 / 管理员取消订单、管理员改价、超时任务取消订单。原来换渠道以外的几处不问网关直接关——客户付了的钱回调进来被拒。
//
// 每张单的结果分六种（probeKind）：
//   - 网关明说没付（含「没有这笔交易」）、线下转账 / USDT（没有网关可问，到账靠人工确认）：可以关；
//   - 已付：当场按回调同一条链路入账（payment_service.handleGatewayPaid）。订单因此付清 → 这次操作不再继续，
//     回「已付」；没因此付清（没入成账，或钱记成了没算进订单）→ 不关它、不让继续，并提醒管理员；
//   - 永远查不清（插件停用 / 已删除 / 不支持查单）：放行，同时发运营提醒；真有人付了，晚到的钱由回调兜底
//     （订单还差这么多就入账，否则记成没算进订单、能在系统里退款），不会丢；
//   - 暂时查不清（网络错误、网关报错）：这张单最后一次发码在 unclearHoldWindow 之内就不让关（回 60712）；
//     超过了就放行（记 WARN），同样靠回调兜底。超时任务另有规矩，见 CancelExpiredOrders。

// unclearHoldWindow 待支付单「暂时查不清」时，最后一次发码以后多久之内不让关它（回 60712）。
//
// 取 30 分钟：客户拿到付款页 / 码以后真去付的，绝大多数几分钟内就付完；回调晚到、网关偶发出错一般也在这个量级里恢复。
// 原来按「建单满 2 小时」放行，而订单默认有效期也是 2 小时（从下单算、支付单总是晚于下单建），默认配置下放行永远赶不上
// 订单过期——一张单的网关出点问题，整张订单就付不了、取消不了（复核 P1-5）。放行以后真有人付了，晚到的钱由回调兜底，不会丢。
// 起算点是这张单最后一次向网关下单（发出付款页 / 码）的时间 payments.extra.issued_at（复用旧单重新下单会刷新，复核 RV8），
// 老数据没有这个键时用 created_at。
const unclearHoldWindow = 30 * time.Minute

// probeQueryLimit 一次最多问几张（免得一次请求里查个没完）。正常一个订单同时开着的待支付单最多一两张：每次换成功都会关掉其余的。
const probeQueryLimit = 3

// probeQueryTimeout 问一张单最多等多久。
const probeQueryTimeout = 15 * time.Second

type probeKind int

const (
	probeNotPaid          probeKind = iota // 网关明说没付（含「没有这笔交易」）
	probeManual                            // 线下转账 / USDT：不问网关
	probeSettled                           // 已付，已当场入账，订单因此付清
	probePaidOnly                          // 已付，但订单没因此付清（当场没入成账，或钱记成了没算进订单）
	probeUnclearPermanent                  // 永远查不清：插件停用 / 已删除 / 不支持查单
	probeUnclearTransient                  // 暂时查不清：网络错误、网关报错
)

// probedPayment 问过的一张待支付单。
type probedPayment struct {
	no, method string
	recent     bool // 最后一次发码在 unclearHoldWindow 之内
	kind       probeKind
	why        string // 查不清的原因（给日志和运营提醒；不带原始报错，原始报错只进日志）
	paid       string // probePaidOnly：网关说已付的金额
	recorded   bool   // probePaidOnly：这笔钱已经记进系统（记成没算进订单、可以在系统里退款）
}

type probeScope int

const (
	probeAllMethods   probeScope = iota // 本单全部待支付单（取消、改价、超时）
	probeSameMethod                     // 只问这个渠道的（同渠道换产品 / 组合支付差额变了，要新建替换的旧单）
	probeOtherMethods                   // 只问别的渠道的（换付款方式、改用余额付）
)

// probePendingPayments 逐张问本单还开着的待支付单（最近 probeQueryLimit 张）。查到一张已付就停：订单状态已经变了。
// 每张用它自己渠道的插件（PaymentPluginForSettle：收费插件授权停了也能查）。exclude 非空时跳过这一张（这次要接着用的那张）。
//
// 一次最多问 probeQueryLimit 张：正常一个订单同时开着的待支付单最多一两张（每次换成功都会关掉其余的），
// 超过的（多个标签页反复点出来的）这次不问、照样随后关掉；关掉以后真有人付了，晚到的钱由回调入账或记成没算进订单，不会丢。
func (s *OrderService) probePendingPayments(ctx context.Context, orderID int64, scope probeScope, method, exclude string) ([]probedPayment, error) {
	q := `SELECT payment_no, payment_method,
	             COALESCE((extra->>'issued_at')::timestamptz, created_at) > NOW() - make_interval(secs => $2::double precision)
	      FROM payments WHERE related_type = 'order' AND related_id = $1 AND status = 0 AND payment_no <> $3`
	args := []any{orderID, unclearHoldWindow.Seconds(), exclude}
	switch scope {
	case probeSameMethod:
		q += ` AND payment_method = $4`
		args = append(args, method)
	case probeOtherMethods:
		q += ` AND payment_method <> $4`
		args = append(args, method)
	}
	q += fmt.Sprintf(` ORDER BY id DESC LIMIT %d`, probeQueryLimit)
	rows, err := globals.DB.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var list []probedPayment
	for rows.Next() {
		var p probedPayment
		if err := rows.Scan(&p.no, &p.method, &p.recent); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		p := &list[i]
		s.probeOne(ctx, orderID, p)
		if p.kind == probeSettled || p.kind == probePaidOnly {
			return list[:i+1], nil
		}
	}
	return list, nil
}

// probeOne 问一张单。
func (s *OrderService) probeOne(ctx context.Context, orderID int64, p *probedPayment) {
	if globals.ManualPaymentMethod(p.method) {
		p.kind = probeManual
		return
	}
	pp, ok := globals.PaymentPluginForSettle(p.method)
	if !ok {
		p.kind, p.why = probeUnclearPermanent, "这个渠道的支付插件已停用或已删除"
		return
	}
	if qc, ok := pp.(plugin.QueryCapability); ok && !qc.CanQuery() {
		p.kind, p.why = probeUnclearPermanent, "这个支付插件不支持查单"
		return
	}
	br := probeBreakerFrom(ctx)
	if br[p.method] {
		hlog.CtxWarnf(ctx, "order_id=%d %s 渠道这一轮查单出过错，%s 这一轮先不问", orderID, p.method, p.no)
		p.kind, p.why = probeUnclearTransient, "查单出错（网络不通或支付渠道报错）"
		return
	}
	qctx, cancel := context.WithTimeout(ctx, probeQueryTimeout)
	res, err := pp.Query(qctx, p.no)
	cancel()
	switch {
	case errors.Is(err, plugin.ErrTradeNotExist):
		p.kind = probeNotPaid // 网关明说没有这笔交易：客户没打开过付款页 / 没扫过码，一定没付
		return
	case err != nil:
		// 原始报错可能带内部地址、网关回的原文：只进日志，提醒里写成通俗的话（第二轮复核 P2-4）
		hlog.CtxWarnf(ctx, "order_id=%d 查 %s 渠道的 %s 出错: %v", orderID, p.method, p.no, err)
		p.kind, p.why = probeUnclearTransient, "查单出错（网络不通或支付渠道报错）"
		if br != nil {
			br[p.method] = true
		}
		return
	case res == nil || !res.Paid:
		p.kind = probeNotPaid
		return
	}
	settled := SettleGatewayPaid != nil && SettleGatewayPaid(ctx, p.method, p.no, res.GatewayTradeNo, res.TotalAmount)
	if settled && s.orderStatusNow(ctx, orderID) == orderStatusPaid {
		p.kind = probeSettled
		hlog.CtxWarnf(ctx, "order_id=%d 查到 %s 渠道的 %s 已付，当场入账", orderID, p.method, p.no)
		return
	}
	p.kind, p.paid, p.recorded = probePaidOnly, money.Normalize(res.TotalAmount), settled
	if !settled {
		// 网关说已付、这边入不了账（金额 / 渠道对不上，或写库失败）：原来只打日志，复核 P2-7
		hlog.CtxErrorf(ctx, "order_id=%d 查到 %s 渠道的 %s 已付（%s），但当场入账没成功", orderID, p.method, p.no, res.TotalAmount)
		s.noticePaidNotSettled(ctx, orderID, p, money.Normalize(res.TotalAmount))
	}
}

// probeBreaker 超时任务一轮里的渠道熔断（第三轮复核 三-P2-2）：一个渠道查单出错（网关报错、网络不通、超时）一次以后，
// 这一轮这个渠道剩下的单不再问，直接按暂时查不清（下一轮再问）。网关卡住时一张单要等满 probeQueryTimeout，原来坏渠道上
// 每张单都等一遍，一轮的时间都耗在它上面，排在后面、在好渠道上的过期订单要等很久才轮到。
// 只有超时任务带它（withProbeBreaker）；客户 / 管理员的一次操作只问一张订单上的几张单，不用。一轮里逐单顺序问，不并发。
type probeBreaker map[string]bool

type probeBreakerKey struct{}

func withProbeBreaker(ctx context.Context) context.Context {
	return context.WithValue(ctx, probeBreakerKey{}, probeBreaker{})
}

// probeBreakerFrom 没带熔断时回 nil（读 nil map 是安全的：一律当没熔断）。
func probeBreakerFrom(ctx context.Context) probeBreaker {
	br, _ := ctx.Value(probeBreakerKey{}).(probeBreaker)
	return br
}

// probeVerdict 用户 / 管理员的一次操作（换付款方式、取消、改价、后台余额扣款）要不要就此停下。三个最多一个非空。
type probeVerdict struct {
	settled  *probedPayment // 已付、已入账、订单付清：不再继续，回「已付」
	paidOnly *probedPayment // 已付、订单没因此付清：不再继续
	unclear  *probedPayment // 暂时查不清、刚发过码：不再继续，回 60712
}

// judgeForAction 按上面的规矩把问过的单归成一个结论；永远查不清的发运营提醒、照样放行。
func (s *OrderService) judgeForAction(ctx context.Context, orderID int64, list []probedPayment, action string) probeVerdict {
	var v probeVerdict
	for i := range list {
		p := &list[i]
		switch p.kind {
		case probeSettled:
			return probeVerdict{settled: p}
		case probePaidOnly:
			return probeVerdict{paidOnly: p}
		case probeUnclearTransient:
			if p.recent {
				hlog.CtxWarnf(ctx, "order_id=%d %s 渠道的 %s 查不清（%s），刚发过码，不让%s", orderID, p.method, p.no, p.why, action)
				if v.unclear == nil {
					v.unclear = p
				}
				continue
			}
			hlog.CtxWarnf(ctx, "order_id=%d %s 渠道的 %s 查不清（%s），最后一次发码已超过 %s，放行%s、随后关掉",
				orderID, p.method, p.no, p.why, unclearHoldWindow, action)
		case probeUnclearPermanent:
			hlog.CtxWarnf(ctx, "order_id=%d %s 渠道的 %s 查不了单（%s），放行%s、随后关掉", orderID, p.method, p.no, p.why, action)
			s.noticeUnprobeable(ctx, orderID, p, action)
		}
	}
	return v
}

// probeOrderPayments 问一遍本单还开着的待支付单并下结论。连有哪些单都查不出来时按「暂时查不清」处理（后面关单也做不成）。
func (s *OrderService) probeOrderPayments(ctx context.Context, orderID int64, scope probeScope, method, exclude, action string) probeVerdict {
	list, err := s.probePendingPayments(ctx, orderID, scope, method, exclude)
	if err != nil {
		hlog.CtxWarnf(ctx, "order_id=%d 查本单待支付单失败: %v", orderID, err)
		return probeVerdict{unclear: &probedPayment{}}
	}
	return s.judgeForAction(ctx, orderID, list, action)
}

// respondPrevPending 回 60712，带上是哪一笔、哪个渠道：付款页据此提示「继续用原来的方式付款」并帮客户选回那个渠道。
func respondPrevPending(ctx context.Context, c *app.RequestContext, p *probedPayment) int {
	if c != nil && p != nil {
		utils.ErrorWithData(ctx, c, code.OrderPrevPaymentPending, map[string]any{
			"prev_payment_no": p.no, "prev_pay_method": p.method,
		})
		c.Abort()
	}
	return code.OrderPrevPaymentPending
}

// guardPendingPayments PayOrder 用：问过本单别的渠道（probeOtherMethods）或同渠道的别的单（probeSameMethod，keep 是这次
// 要接着用的那张、不问）以后，要不要就此返回。done=true 时调用方直接返回 (resp, rc)。
func (s *OrderService) guardPendingPayments(ctx context.Context, c *app.RequestContext, current *entity.Order, scope probeScope, method, keep string, resp *order.PayOrderResp) (int, bool) {
	v := s.probeOrderPayments(ctx, current.Id, scope, method, keep, "换付款方式")
	switch {
	case v.settled != nil:
		// 前端按 pay_status=paid 刷新订单；pay_method 是真正付钱的渠道（结果页要用）
		s.fillPaidResp(ctx, current, v.settled.no, resp)
		return code.OrderSuccess, true
	case v.paidOnly != nil:
		if c != nil {
			utils.ErrorDetail(ctx, c, code.OrderPayFailed, msgPaidAtGateway)
			c.Abort()
		}
		return code.OrderPayFailed, true
	case v.unclear != nil:
		return respondPrevPending(ctx, c, v.unclear), true
	}
	return 0, false
}

// guardBeforeClose 取消订单（客户 / 管理员）、管理员改价用：关掉本单全部待支付单之前先问网关（复核 P1-4）。
// 已付并入账 → 回订单已支付（不再取消 / 改价）；已付没入成账、暂时查不清 → 回 60712；其余放行。
func (s *OrderService) guardBeforeClose(ctx context.Context, c *app.RequestContext, orderID int64, action string) (int, bool) {
	v := s.probeOrderPayments(ctx, orderID, probeAllMethods, "", "", action)
	switch {
	case v.settled != nil:
		return code.OrderAlreadyPaid, true
	case v.paidOnly != nil:
		return respondPrevPending(ctx, c, v.paidOnly), true
	case v.unclear != nil:
		return respondPrevPending(ctx, c, v.unclear), true
	}
	return 0, false
}

// otherChannelBlocks 后台余额扣款、系统任务余额付用：别的渠道的单查到已付（已当场入账、订单付清）回订单已支付，
// 已付没入成账回支付失败，暂时查不清回 code.OrderPrevPaymentPending；ok=false 表示可以付。
func (s *OrderService) otherChannelBlocks(ctx context.Context, orderID int64) (int, bool) {
	v := s.probeOrderPayments(ctx, orderID, probeOtherMethods, "balance", "", "用余额付")
	switch {
	case v.settled != nil:
		return code.OrderAlreadyPaid, true
	case v.paidOnly != nil:
		return code.OrderPayFailed, true
	case v.unclear != nil:
		return code.OrderPrevPaymentPending, true
	}
	return 0, false
}

// fillPaidResp 「已付」回包：pay_method 是订单上记的真正付清它的方式（换付款方式时查到上一笔已付，就是上一笔的渠道）；
// amount 是订单应付总额（第二轮复核 P2-3：原来是这次本来要付的金额，组合支付时是冻结后的差额，和「已付」对不上）。
func (s *OrderService) fillPaidResp(ctx context.Context, current *entity.Order, paymentNo string, resp *order.PayOrderResp) {
	resp.OrderNo = current.OrderNo
	resp.Amount = money.Format(money.Parse(string(current.PayableAmount)))
	resp.PayStatus = "paid"
	resp.PayMode = plugin.PayModePaid
	resp.PayUrl = ""
	resp.PaymentNo = paymentNo
	resp.PayMethod = s.orderPayMethod(ctx, current.Id)
}

// orderPayMethod 订单上记的付款方式（orders.payment_method）。
func (s *OrderService) orderPayMethod(ctx context.Context, orderID int64) string {
	var m string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(payment_method, '') FROM orders WHERE id = $1`, orderID).Scan(&m)
	return m
}

// orderStatusNow 订单现在的状态（不加锁的一次读）；读不到回 -1。
func (s *OrderService) orderStatusNow(ctx context.Context, orderID int64) int16 {
	var st int16
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, orderID).Scan(&st); err != nil {
		return -1
	}
	return st
}

// ReviewNoticeDue 同一张支付单「网关说已付、没入账」的运营提醒（事件 pay.duplicate）要不要发：一张单 24 小时最多一条。
// 回调兜底没入账（payment_service.reportUnsettledPaid）和查单时没入成账（noticePaidNotSettled）说的是同一件事，共用这个键
// （第二轮复核 P2-4：原来各用各的键、各 1 小时一条，超时任务每 10 分钟查一遍，一张卡住的单一天能刷几十条）。
// 「查不了网关、已放行」另用一个键（unprobeableNoticeDue）：那条说的是「不知道付没付」，之后真收到钱没入账要照发
// （第三轮复核 三-P2-1：原来三类共用这个键，前一条把后一条吞了）。告警（MONEY-ALERT）照旧按各自的键去重，不受这里影响。
// 超时任务等满 24 小时放弃时的那一条另算（noticeGiveUp）。
func ReviewNoticeDue(ctx context.Context, paymentNo string) bool {
	return alert.Dedup(ctx, "pay_review:"+paymentNo, 24*time.Hour)
}

// unprobeableNoticeDue 同一张支付单「查不了网关、已放行」的运营提醒：24 小时最多一条（和 ReviewNoticeDue 分开，见上）。
func unprobeableNoticeDue(ctx context.Context, paymentNo string) bool {
	return alert.Dedup(ctx, "pay_unprobeable:"+paymentNo, 24*time.Hour)
}

// noticeUnprobeable 一张待支付单查不了网关（插件停用 / 不支持查单），系统放行并关掉了它：发运营提醒（unprobeableNoticeDue）。
func (s *OrderService) noticeUnprobeable(ctx context.Context, orderID int64, p *probedPayment, action string) {
	if !unprobeableNoticeDue(ctx, p.no) {
		return
	}
	orderNo := s.orderNoOf(ctx, orderID)
	var amount string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT amount::numeric(20,2)::text FROM payments WHERE payment_no = $1`, p.no).Scan(&amount)
	detail := fmt.Sprintf("订单 %s 要%s，它在 %s 上未关闭的支付单 %s（%s）无法向支付渠道查单（%s），系统没法确认客户有没有在那边付过款，"+
		"已放行并关闭这张单。如果真收到了钱，会自动入账或记成「没算进订单」并再次提醒。",
		orderNo, action, p.method, p.no, amount, p.why)
	notify_service.NotifyOps(ctx, notify_service.EventPayDuplicate,
		"收款待核对：订单 "+orderNo+" 的支付单 "+p.no+" 查不了单，已关掉",
		detail+"\n请到 "+p.method+" 的渠道后台按支付单号核对：客户确实付了的话，晚到的付款通知会自动入账或记成「没算进订单」（要退给客户：在后台「支付记录」里对这张支付单点「退回多收的钱」，再到「审批中心」通过）；"+
			"如果一直没收到通知，就在后台「支付记录」里对这张单点「确认收款」，再按提醒处理。",
		map[string]string{"order_no": orderNo, "payment_no": p.no, "pay_method": p.method, "amount": amount, "detail": detail})
}

// noticePaidNotSettled 查单时网关说已付、这边入不了账：MONEY-ALERT（每张单 1 小时一条）+ 运营提醒（ReviewNoticeDue；
// 查单时当场入账走的是回调同一条路，那边没入成账已经发过一条的话这里不再发）。
func (s *OrderService) noticePaidNotSettled(ctx context.Context, orderID int64, p *probedPayment, amount string) {
	orderNo := s.orderNoOf(ctx, orderID)
	if alert.Dedup(ctx, "pay_unsettled:"+p.no, time.Hour) {
		alert.Moneyf(ctx, alert.ScenarioGatewayOrderFailed,
			"order_no=%s payment_no=%s(渠道 %s) 查单网关说已付 %s，但当场入账没成功，请人工核对", orderNo, p.no, p.method, amount)
	}
	if !ReviewNoticeDue(ctx, p.no) {
		return
	}
	detail := fmt.Sprintf("订单 %s 的支付单 %s（%s）向网关查单，网关说已经付了 %s，但系统当场没能入账（金额或渠道和支付单对不上，或写库失败）。",
		orderNo, p.no, p.method, amount)
	notify_service.NotifyOps(ctx, notify_service.EventPayDuplicate,
		"收款待核对：订单 "+orderNo+" 的支付单 "+p.no+" 网关说已付、没入成账",
		detail+"\n请到渠道后台核对这笔交易：金额对得上就在后台支付记录里对这张单「补单」或「确认收款」；对不上请联系技术核对。",
		map[string]string{"order_no": orderNo, "payment_no": p.no, "pay_method": p.method, "amount": amount, "detail": detail})
}

// noticeGiveUp 超时任务：过期订单名下的一张待支付单等满 expiredUnclearGiveUp 仍是「网关说已付、入不了账」或「查不清」，
// 订单照样取消、这张单关掉：发一条运营提醒（每张单一次；和上面两条分开——这条说的是订单已经取消了）。
// 两种情况说法不一样（第二轮复核 P2-4：原来都套「查不了网关、晚到的回调会自动入账」，网关说已付的那种其实钱没记进系统、只能在渠道后台退）。
func (s *OrderService) noticeGiveUp(ctx context.Context, orderID int64, p *probedPayment) {
	if !alert.Dedup(ctx, "pay_giveup:"+p.no, 7*24*time.Hour) {
		return
	}
	orderNo := s.orderNoOf(ctx, orderID)
	var amount string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT amount::numeric(20,2)::text FROM payments WHERE payment_no = $1`, p.no).Scan(&amount)
	hours := int(expiredUnclearGiveUp.Hours())
	var subject, detail, advice string
	if p.kind == probePaidOnly {
		subject = "收款待核对：订单 " + orderNo + " 的支付单 " + p.no + "，支付渠道显示已付但一直没能入账，订单已超时取消"
		detail = fmt.Sprintf("订单 %s 过期已超过 %d 小时。它在 %s 上的支付单 %s（%s）向支付渠道查单显示已付 %s，但系统一直没能入账"+
			"（金额或渠道和支付单对不上），这笔钱没有记进系统。订单已按超时取消，这张单已关闭，订单上冻结的余额已退回。",
			orderNo, hours, p.method, p.no, amount, p.paid)
		advice = "请到 " + p.method + " 的渠道后台核对这笔交易：确实收到了钱，就在渠道后台原路退给客户（这笔没记进系统，系统里退不了），或联系技术核对。"
	} else {
		subject = "收款待核对：订单 " + orderNo + " 的支付单 " + p.no + " 一直查不清是否已付，订单已超时取消"
		detail = fmt.Sprintf("订单 %s 过期已超过 %d 小时。它在 %s 上的支付单 %s（%s）一直查不清客户有没有付（%s）。"+
			"订单已按超时取消，这张单已关闭，订单上冻结的余额已退回。",
			orderNo, hours, p.method, p.no, amount, p.why)
		advice = "请到 " + p.method + " 的渠道后台按支付单号核对：客户确实付了的话，晚到的付款通知会把这笔记成「没算进订单」（要退给客户：在后台「支付记录」里对这张支付单点「退回多收的钱」，再到「审批中心」通过）；" +
			"如果一直没收到通知，就在后台「支付记录」里对这张单点「确认收款」，再按提醒处理。"
	}
	notify_service.NotifyOps(ctx, notify_service.EventPayDuplicate, subject, detail+"\n"+advice,
		map[string]string{"order_no": orderNo, "payment_no": p.no, "pay_method": p.method, "amount": amount, "detail": detail})
}

func (s *OrderService) orderNoOf(ctx context.Context, orderID int64) string {
	var no string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT order_no FROM orders WHERE id = $1`, orderID).Scan(&no)
	return no
}

// lockOrderForGatewayPay 纯网关（和组合支付的差额）建单 / 复用之前，在短事务里锁住订单行复查（2.6.3.1 A2，复核 P1-3）。
//
// PayOrder 开头读订单没加锁：回调恰好在中间把订单付清、或另一个标签页刚用余额冻了一部分，原来照样按锁外读的金额建单下单。
// 现在锁内同时复查状态和还差多少：insert 拿到锁内算的 remaining，金额以它为准（新建的支付单在同一个事务里插）。
// 回调那边（ApplyGatewayMoneyTx）同样 SELECT ... FOR UPDATE 这一行，两边在这里串行。
// 返回 code.OrderSuccess 才能接着下单；订单已付清（含还差 0 元）回 code.OrderAlreadyPaid。
func (s *OrderService) lockOrderForGatewayPay(ctx context.Context, orderID int64, insert func(tx pgx.Tx, remaining string) error) int {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return code.OrderPayFailed
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交后回滚是空操作
	var (
		status    int16
		expired   bool
		remaining string
	)
	if err := tx.QueryRow(ctx, `
		SELECT status, (expires_at IS NOT NULL AND expires_at <= NOW()),
		       (payable_amount - COALESCE(paid_amount, 0))::numeric::text
		FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&status, &expired, &remaining); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return code.OrderNotFound
		}
		hlog.CtxWarnf(ctx, "PayOrder: 锁订单复查失败 order_id=%d: %v", orderID, err)
		return code.OrderPayFailed
	}
	switch {
	case status == orderStatusPaid || (status == orderStatusPending && !money.IsPositive(remaining)):
		hlog.CtxWarnf(ctx, "PayOrder: order_id=%d 锁内复查订单已付清，不再建单下单", orderID)
		return code.OrderAlreadyPaid
	case status != orderStatusPending:
		return code.OrderInvalidStatus
	case expired:
		return code.OrderExpired
	}
	// 续费单、升配单：机器和开单时不一样了的，不建单、不发码（service_instance_service/change_guard.go）
	if rc := service_instance_service.CheckChangeOrder(ctx, tx, orderID); rc != code.Success {
		return rc
	}
	if insert != nil {
		if err := insert(tx, money.Normalize(remaining)); err != nil {
			hlog.CtxErrorf(ctx, "PayOrder: 建支付单失败 order_id=%d: %v", orderID, err)
			return code.OrderPayFailed
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return code.OrderPayFailed
	}
	return code.OrderSuccess
}

// issueOutcome 网关下单成功以后，这张码能不能交给客户（finishIssuedPayment 的结果）。
type issueOutcome int

const (
	issueOK            issueOutcome = iota // 可以交给客户
	issueOrderPaid                         // 下单这一会儿订单被别的支付单付清了
	issueAmountChanged                     // 订单还差的金额变了 / 这张单被关了（另一个标签页刚冻了余额、改价、组合支付回退）
	issueOrderClosed                       // 订单被取消 / 关闭了
	issueOrderExpired                      // 订单过期了
)

// finishIssuedPayment 网关下单成功以后，在锁内复查一遍再把码交给客户（2.6.3.1 A2，复核 P0-1 / P2-5）。
//
// 加锁顺序同取消 / 回调：先本单全部支付单，再订单行。订单还待支付、还差的正好是这张单的金额、这张单还待支付：
// 关掉本单其余待支付单（换渠道），在这张单上记下发码时间 extra.issued_at（「暂时查不清」放行时间按它算），交给客户。
// 否则这张码不交给客户、关掉它：订单已付清回已付（paidBy 是付清它的那张单），金额变了 / 订单关了按对应结果回。
// 写库出错时不关别的单、照常交给客户（和 2.6.3.1 之前一样，别的单靠回调兜底）。
func (s *OrderService) finishIssuedPayment(ctx context.Context, orderID int64, paymentNo string) (issueOutcome, string) {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 下单后复查开事务失败 order_id=%d: %v", orderID, err)
		return issueOK, ""
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := lockOrderPayments(ctx, tx, orderID); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 下单后复查锁支付单失败 order_id=%d: %v", orderID, err)
		return issueOK, ""
	}
	var (
		ost       int16
		expired   bool
		remaining string
		pst       int16
		amount    string
	)
	if err := tx.QueryRow(ctx, `
		SELECT status, (expires_at IS NOT NULL AND expires_at <= NOW()),
		       (payable_amount - COALESCE(paid_amount, 0))::numeric::text
		FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&ost, &expired, &remaining); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 下单后复查订单失败 order_id=%d: %v", orderID, err)
		return issueOK, ""
	}
	if err := tx.QueryRow(ctx, `SELECT status, amount::numeric::text FROM payments WHERE payment_no = $1`, paymentNo).Scan(&pst, &amount); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 下单后复查支付单失败 payment_no=%s: %v", paymentNo, err)
		return issueOK, ""
	}
	out, why := issueOK, ""
	switch {
	case ost == orderStatusPaid:
		out, why = issueOrderPaid, remarkClosedPaidByOther
	case ost != orderStatusPending:
		out, why = issueOrderClosed, remarkClosedOrderClosed
	case expired:
		out, why = issueOrderExpired, remarkClosedOrderClosed
	case pst != paymentStatusPending || money.Cmp(amount, remaining) != 0:
		out, why = issueAmountChanged, remarkClosedStaleAmount
	}
	if out != issueOK {
		if _, err := tx.Exec(ctx, `
			UPDATE payments SET status = $2, remark = COALESCE(NULLIF(remark, ''), '') || $3::text, updated_at = NOW()
			WHERE payment_no = $1 AND status = 0`, paymentNo, paymentStatusClosed, why); err != nil {
			hlog.CtxWarnf(ctx, "PayOrder: 关支付单 %s 失败: %v", paymentNo, err)
		}
		paidBy := ""
		if out == issueOrderPaid {
			_ = tx.QueryRow(ctx, `
				SELECT payment_no FROM payments
				WHERE related_type = 'order' AND related_id = $1 AND status = 1
				  AND NOT (COALESCE(extra, '{}'::jsonb) ? 'duplicate_of')
				ORDER BY (COALESCE(payment_gateway, '') = 'internal'), paid_at DESC NULLS LAST, id DESC LIMIT 1`, orderID).Scan(&paidBy)
		}
		if err := tx.Commit(ctx); err != nil {
			hlog.CtxWarnf(ctx, "PayOrder: 关支付单 %s 提交失败: %v", paymentNo, err)
		}
		return out, paidBy
	}
	// 新单下成了，才关本单其余的待支付单（同渠道换产品的旧单、别的渠道的单）。它们多数在下单前问过网关（别的渠道、同渠道
	// 各最多 probeQueryLimit 张）；之后别的页面新开的、超过张数没问到的，关了以后真有人付了，晚到的钱由回调入账（金额正好是
	// 还差的）或记成没算进订单（ApplyGatewayMoneyTx），不会丢。
	if _, err := tx.Exec(ctx, `
		UPDATE payments
		SET status = $3, remark = COALESCE(NULLIF(remark, ''), '') || $4::text, updated_at = NOW()
		WHERE related_type = 'order' AND related_id = $1 AND payment_no <> $2 AND status = 0 AND NOT `+repo.VoucherWaitingPaymentSQL("payments"),
		orderID, paymentNo, paymentStatusClosed, RemarkClosedSwitch); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 关本单其余待支付单失败 order_id=%d: %v", orderID, err)
		return issueOK, ""
	}
	if _, err := tx.Exec(ctx, `
		UPDATE payments SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('issued_at', NOW()), updated_at = NOW()
		WHERE payment_no = $1`, paymentNo); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 记发码时间失败 payment_no=%s: %v", paymentNo, err)
		return issueOK, ""
	}
	if err := tx.Commit(ctx); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 下单后复查提交失败 order_id=%d: %v", orderID, err)
	}
	return issueOK, ""
}

// closePaymentNo 关掉本单的这一张待支付单（只动 status=0 的），备注追加原因。
func (s *OrderService) closePaymentNo(ctx context.Context, orderID int64, paymentNo, why string) {
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE payments SET status = $3, remark = COALESCE(NULLIF(remark, ''), '') || $4::text, updated_at = NOW()
		WHERE payment_no = $1 AND related_type = 'order' AND related_id = $2 AND status = 0`,
		paymentNo, orderID, paymentStatusClosed, why); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 关支付单 %s 失败 order_id=%d: %v", paymentNo, orderID, err)
	}
}
