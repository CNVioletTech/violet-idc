package order_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/repo"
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
	cancelled, closed, _ = RunOrderTimeoutChecked(ctx)
	return cancelled, closed
}

// RunOrderTimeoutChecked 同 RunOrderTimeout，另外告诉调用方超时订单这次有没有处理：上一轮还没跑完时回 ErrOrderTimeoutBusy
// （超时的充值单照常关）。后台「补跑」用它，好把「这次跳过了」回给管理员（第三轮复核 三-P2-2：原来回成功、取消了 0 张）。
func RunOrderTimeoutChecked(ctx context.Context) (cancelled, closed int64, err error) {
	cancelled, err = cancelExpiredOrdersExclusive(ctx)
	return cancelled, ClosePendingPayments(ctx), err
}

// ErrOrderTimeoutBusy 上一轮超时取消还没跑完（多半在等网关查单），这一轮没有处理超时订单。
var ErrOrderTimeoutBusy = errors.New("previous order timeout round is still running")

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
//
// 关之前先问网关（2.6.3.1 复核 P1-4，原来不问直接关）：名下还开着的待支付单逐张查（规矩见 pay_switch_guard.go）——
//   - 已付：当场入账（订单因此付清就不取消了）；
//   - 网关明说没付 / 线下单 / 永远查不清（插件停用、不支持查单，发运营提醒）：照常取消；
//   - 暂时查不清（网络错误、网关报错）或网关说已付却没入成账：这一轮先不取消，下一轮（10 分钟后）再查；
//     订单过期超过 expiredUnclearGiveUp 仍是这样，就取消并发运营提醒——不能让一张单的网关问题把冻结的余额永远扣着；
//   - 对公转账 / USDT 单传过付款凭证、或审批中心已经开始审：先不取消，最多再等 repo.VoucherHoldDays 天（pay-17，见 voucher_hold.go）。
//
// 同一时刻只跑一轮（第二轮复核 P2-6）：问网关一张最多等 probeQueryTimeout，网关卡住时一轮可能跑过 10 分钟，原来下一轮
// 定时任务、后台补跑、别的副本会和它叠着跑、同一张单一起查。现在先抢一条租约（见 cancelExpiredLease）：没抢到的等
// cancelExpiredLockWait，仍抢不到这一轮就跳过（后台补跑会收到 ErrOrderTimeoutBusy）。
// 一轮里一个渠道查单出错一次，这一轮这个渠道剩下的单不再问（probeBreaker），坏网关一轮最多耗一张单的 probeQueryTimeout；
// 问网关总共最多花 cancelExpiredProbeBudget：超了以后名下还有待支付单的订单留到下一轮，没有待支付单的照常取消。
func CancelExpiredOrders(ctx context.Context) int64 {
	n, _ := cancelExpiredOrdersExclusive(ctx)
	return n
}

func cancelExpiredOrdersExclusive(ctx context.Context) (int64, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, nil
	}
	lease := newCancelExpiredLease()
	var got bool
	// 抢不到先等一小会儿（两轮只是碰巧挨着、上一轮马上就完时不白跳一轮），还抢不到就跳过
	for deadline := time.Now().Add(cancelExpiredLockWait); ; {
		var err error
		if got, err = lease.acquire(ctx); err != nil {
			hlog.CtxErrorf(ctx, "CancelExpiredOrders acquire lease failed: %v", err)
			return 0, err
		}
		if got || time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !got {
		hlog.CtxWarnf(ctx, "CancelExpiredOrders: 上一轮还没跑完（可能卡在问网关），这一轮跳过")
		return 0, ErrOrderTimeoutBusy
	}
	defer lease.release(ctx)
	return cancelExpiredOrders(ctx, lease), nil
}

// cancelExpiredProbeBudget 超时任务一轮里问网关最多花多久（见 CancelExpiredOrders）。
const cancelExpiredProbeBudget = 5 * time.Minute

// cancelExpiredLockWait 上一轮还在跑时，这一轮最多等它多久再跳过。
const cancelExpiredLockWait = 2 * time.Second

// 超时任务「同一时刻只跑一轮」的租约：plugin_kv 表里一行（键 cancelExpiredLeaseKey，值是这一轮的随机令牌，带过期时间）。
// 原来用会话级 advisory lock，要整轮占着连接池里的一条连接：APP_DATABASE_MAX_CONNS=1 时拿到锁以后自己再也借不到连接，
// 定时任务永远卡住、整站的库跟着卡住（第三轮复核 三-P2-2）。租约只在抢、续、放的那一下借连接。
// 一轮里每隔 cancelExpiredLeaseRenew 续一次（一张单最多问 probeQueryLimit 次、每次最多 probeQueryTimeout，远小于有效期）；
// 进程中途死掉的话，最多 cancelExpiredLeaseTTL 以后下一轮照常抢得到。续不上（过期后被别的副本抢走）就停下这一轮。
// 键带「.」，WASM 插件的键（「插件标识:键」，标识只含小写字母、数字、下划线）不会和它撞。
const (
	cancelExpiredLeaseKey   = "core.order_timeout.lease"
	cancelExpiredLeaseTTL   = 3 * time.Minute
	cancelExpiredLeaseRenew = 30 * time.Second
)

type cancelExpiredLease struct {
	token   string
	renewed time.Time
}

func newCancelExpiredLease() *cancelExpiredLease {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return &cancelExpiredLease{token: hex.EncodeToString(b)}
}

// acquire 没有这条租约、或已经过期，就抢到。
func (l *cancelExpiredLease) acquire(ctx context.Context) (bool, error) {
	tag, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO plugin_kv (k, v, expires_at, updated_at)
		VALUES ($1, $2, NOW() + make_interval(secs => $3::double precision), NOW())
		ON CONFLICT (k) DO UPDATE SET v = EXCLUDED.v, expires_at = EXCLUDED.expires_at, updated_at = NOW()
		WHERE plugin_kv.expires_at IS NULL OR plugin_kv.expires_at <= NOW()`,
		cancelExpiredLeaseKey, l.token, cancelExpiredLeaseTTL.Seconds())
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		l.renewed = time.Now()
		return true, nil
	}
	return false, nil
}

// keep 离上次续租超过 cancelExpiredLeaseRenew 就续一次；租约已经不是这一轮的了（或续不上）回 false。
func (l *cancelExpiredLease) keep(ctx context.Context) bool {
	if time.Since(l.renewed) < cancelExpiredLeaseRenew {
		return true
	}
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE plugin_kv SET expires_at = NOW() + make_interval(secs => $3::double precision), updated_at = NOW() WHERE k = $1 AND v = $2`,
		cancelExpiredLeaseKey, l.token, cancelExpiredLeaseTTL.Seconds())
	if err != nil || tag.RowsAffected() != 1 {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders: 续租失败（%v），这一轮停下", err)
		return false
	}
	l.renewed = time.Now()
	return true
}

// release 放掉这一轮的租约（只删自己的）；ctx 取消了也要放（不然要等它过期，下一轮才抢得到）。
func (l *cancelExpiredLease) release(ctx context.Context) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := globals.DB.Pool.Exec(rctx, `DELETE FROM plugin_kv WHERE k = $1 AND v = $2`, cancelExpiredLeaseKey, l.token); err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders release lease failed: %v", err)
	}
}

func cancelExpiredOrders(ctx context.Context, lease *cancelExpiredLease) int64 {
	s := Get()
	// 先过期的先处理：一轮问网关超时的话，留到下一轮的是后过期的
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT id, expires_at < NOW() - make_interval(secs => $1::double precision)
		 FROM orders WHERE status = 0 AND expires_at IS NOT NULL AND expires_at < NOW() ORDER BY expires_at, id`,
		expiredUnclearGiveUp.Seconds())
	if err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders list failed: %v", err)
		return 0
	}
	type cand struct {
		id     int64
		giveUp bool
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if rows.Scan(&c.id, &c.giveUp) == nil {
			cands = append(cands, c)
		}
	}
	rows.Close()
	if len(cands) == 0 {
		return 0
	}
	// 先在事务外逐单问网关（网络调用不能夹在锁里），挑出能取消的。这一轮里一个渠道查单出错一次就不再问它（probeBreaker）
	var candidates []int64
	pctx := withProbeBreaker(ctx)
	started, deferred := time.Now(), 0
	for _, c := range cands {
		if !lease.keep(ctx) {
			return 0
		}
		if time.Since(started) > cancelExpiredProbeBudget && s.hasPendingOrderPayments(ctx, c.id) {
			deferred++
			continue
		}
		if s.expiredOrderCancellable(pctx, c.id, c.giveUp) {
			candidates = append(candidates, c.id)
		}
	}
	if deferred > 0 {
		hlog.CtxWarnf(ctx, "CancelExpiredOrders: 这一轮问网关已超过 %s，还有 %d 张过期订单名下有待支付单，留到下一轮", cancelExpiredProbeBudget, deferred)
	}
	if len(candidates) == 0 || !lease.keep(ctx) {
		return 0
	}

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders begin tx failed: %v", err)
		return 0
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交成功后回滚是 no-op

	// 锁住候选订单名下的支付单 → 再按条件取消。
	// 加锁顺序（payments → orders → asset_accounts）与取消/回调/组合支付回退一致，
	// 网关回调正在入账的单会等它提交，提交后 NOT EXISTS 看到成功（并算进了订单）的支付单就跳过这单，
	// 由回调那边把订单置已支付（回调看到的仍是待支付）。
	if _, err = collectInts(tx.Query(ctx,
		`SELECT id FROM payments WHERE related_type = 'order' AND related_id = ANY($1) ORDER BY id FOR UPDATE`, candidates)); err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders lock payments failed: %v", err)
		return 0
	}
	// 标了 duplicate_of 的成功支付单（没算进订单、单独退款）不挡取消（2.6.3.1 复核 P0-1）。
	// 上面挑完单到这里之间客户刚传了凭证的，同一个条件再判一次（传凭证改的是支付单那一行，上面已经锁住）
	orderIDs, err := collectInts(tx.Query(ctx,
		`UPDATE orders
		 SET status = 2, cancelled_at = NOW(), updated_at = NOW()
		 WHERE id = ANY($1) AND status = 0 AND expires_at IS NOT NULL AND expires_at < NOW()
		   AND NOT EXISTS (SELECT 1 FROM payments p WHERE p.related_type = 'order' AND p.related_id = orders.id
		                     AND p.status = 1 AND COALESCE(p.payment_gateway, '') <> 'internal'
		                     AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of'))
		   AND NOT `+repo.VoucherHeldOrderSQL("orders")+`
		 RETURNING id`, candidates))
	if err != nil {
		hlog.CtxErrorf(ctx, "CancelExpiredOrders failed: %v", err)
		return 0
	}
	if skipped := len(candidates) - len(orderIDs); skipped > 0 {
		hlog.CtxWarnf(ctx, "CancelExpiredOrders: %d 单已过期但名下有外部渠道收款成功的支付单、或刚传了付款凭证，未取消，等回调/人工处置", skipped)
	}
	if len(orderIDs) == 0 {
		return 0
	}

	// 等满上限还没人确认的（传过凭证），关掉之前先记下来，提交后提醒管理员
	gaveUp := voucherPayments(ctx, tx, orderIDs)

	// 同批订单下所有还挂着的支付单一并关闭（3 = 已关闭，口径见 repo/payment_repo.go）。
	if _, err = tx.Exec(ctx,
		`UPDATE payments
		 SET status = $1, remark = COALESCE(NULLIF(remark, ''), '') || $4::text, updated_at = NOW()
		 WHERE status = $2 AND related_type = 'order' AND related_id = ANY($3)`,
		paymentStatusClosed, paymentStatusPending, orderIDs, remarkClosedOrderClosed); err != nil {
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
	noticeVoucherGaveUp(ctx, gaveUp)
	return int64(len(orderIDs))
}

// expiredUnclearGiveUp 超时任务遇到「暂时查不清」的待支付单时，订单过期多久以后不再等、照样取消（并发运营提醒）。
// 取 24 小时：网关故障、回调地址配错这类问题一天之内总有人处理；再等下去冻结的余额一直扣着、订单一直挂着。
// 取消以后真有人付了，晚到的钱由回调兜底（记成没算进订单、可以退款），不会丢。
const expiredUnclearGiveUp = 24 * time.Hour

// expiredOrderCancellable 超时任务：这张过期订单名下的待支付单问过网关以后，这一轮能不能取消（规矩见 CancelExpiredOrders）。
func (s *OrderService) expiredOrderCancellable(ctx context.Context, orderID int64, giveUp bool) bool {
	list, err := s.probePendingPayments(ctx, orderID, probeAllMethods, "", "")
	if err != nil {
		hlog.CtxWarnf(ctx, "CancelExpiredOrders: order_id=%d 查待支付单失败，这一轮先不取消: %v", orderID, err)
		return false
	}
	held := orderVoucherHeld(ctx, orderID) // 传过付款凭证、在等财务确认（voucher_hold.go）
	var waiting []*probedPayment
	for i := range list {
		p := &list[i]
		switch p.kind {
		case probeSettled:
			return false // 订单已付清
		case probePaidOnly:
			if p.recorded {
				// 钱已经记进系统（没算进订单、可以在系统里退款，那边另有提醒）：这张单不再待支付，不用等
				continue
			}
			waiting = append(waiting, p)
		case probeUnclearTransient:
			waiting = append(waiting, p)
		case probeUnclearPermanent:
			if !held { // 这条提醒说的是「已放行并关掉」，还留着的单不发
				s.noticeUnprobeable(ctx, orderID, p, "超时取消")
			}
		}
	}
	if held {
		noticeVoucherWaiting(ctx, orderID)
		return false
	}
	if len(waiting) == 0 {
		return true
	}
	if !giveUp {
		for _, p := range waiting {
			hlog.CtxWarnf(ctx, "CancelExpiredOrders: order_id=%d 的 %s（%s）还查不清（%s），这一轮先不取消", orderID, p.no, p.method, p.why)
		}
		return false
	}
	for _, p := range waiting {
		hlog.CtxWarnf(ctx, "CancelExpiredOrders: order_id=%d 过期已超过 %s，%s（%s）仍没结论，照样取消", orderID, expiredUnclearGiveUp, p.no, p.method)
		s.noticeGiveUp(ctx, orderID, p)
	}
	return true
}

// hasPendingOrderPayments 订单名下还有没有待支付单。
func (s *OrderService) hasPendingOrderPayments(ctx context.Context, orderID int64) bool {
	var ok bool
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payments WHERE related_type = 'order' AND related_id = $1 AND status = 0)`, orderID).Scan(&ok)
	return ok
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
