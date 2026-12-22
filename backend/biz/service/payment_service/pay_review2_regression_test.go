package payment_service

// 2.6.3.1 路 1 付款 · 第二轮复核指出的问题的回归用例：两个标签页时组合支付的回退误伤别人交出去的码（新 P1-1）、
// 网关明说「没有这笔单」被当成查不清（新 P1-2）、余额付清用锁外金额（新 P1-3），以及复用旧单不问同渠道别的单、
// 组合支付锁内余额够整单、「已付」回包金额、超时任务提醒刷屏、券在保存点外核销、超时任务叠跑（新 P2）。
// 用的是 pay_switch_channel_test.go 里的假渠道 swPay（进程内，不连外网）。要测试库。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

// hookQueryPay 在 swPay 上加一个「查单时先跑一次」的钩子：模拟 PayOrder 问旧单网关的那几秒里发生的事。
// block 非空时查单先等它关上（模拟网关卡住）。
type hookQueryPay struct {
	*swPay
	hmu     sync.Mutex
	onQuery func()
	block   chan struct{}
}

func (p *hookQueryPay) Query(ctx context.Context, no string) (*plugin.PaymentQueryResult, error) {
	p.hmu.Lock()
	f, blk := p.onQuery, p.block
	p.onQuery = nil
	p.hmu.Unlock()
	if f != nil {
		f()
	}
	if blk != nil {
		<-blk
	}
	return p.swPay.Query(ctx, no)
}

func (e *gwEnv) newHookQueryPay(name string) *hookQueryPay {
	e.t.Helper()
	fake := &hookQueryPay{swPay: &swPay{name: name, paid: map[string]string{}}}
	if !plugin.Replace(fake) {
		e.t.Fatal("register fake plugin failed")
	}
	e.t.Cleanup(func() { plugin.Unregister(name) })
	if err := e.pm.SetEnabled(e.ctx, name, true); err != nil {
		e.t.Fatal(err)
	}
	return fake
}

// addCash 客户的现金余额多了一笔（充值到账、退款到余额）。
func (e *gwEnv) addCash(amount string) {
	e.t.Helper()
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE asset_accounts SET balance = balance + $2::numeric WHERE tenant_id = $1 AND type = 'cash'`, e.tenantID, amount); err != nil {
		e.t.Fatal(err)
	}
}

func (p *swPay) wasQueried(no string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, q := range p.queries {
		if q == no {
			return true
		}
	}
	return false
}

// payWithBody 同 payWith，另外回出错时写给客户的话（ErrorDetail 写进响应体）。
func (e *gwEnv) payWithBody(method string, oid int64) (*order.PayOrderResp, int, string) {
	c := e.reqCtx("")
	r, rc := order_service.Get().PayOrder(e.ctx, c, &order.PayOrderReq{Id: oid, PayMethod: method})
	return r, rc, string(c.Response.Body())
}

// opsNoticeCount 这张订单的「收款待核对」运营提醒一共发了几条（提醒是后台发的：等到条数稳定再数）。
func (e *gwEnv) opsNoticeCount(orderNo string) int {
	e.t.Helper()
	e.t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM notification_logs WHERE event = 'pay.duplicate' AND content LIKE '%' || $1 || '%'`, orderNo)
	})
	last, stable := -1, 0
	for i := 0; i < 40 && stable < 5; i++ {
		var n int
		// 一条提醒按渠道各落一行通知记录：按渠道分别数，取最多的那个渠道
		_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(MAX(n), 0) FROM (SELECT channel, COUNT(*) AS n FROM notification_logs
			WHERE event = 'pay.duplicate' AND tenant_id = 0 AND content LIKE '%' || $1 || '%' GROUP BY channel) t`, orderNo).Scan(&n)
		if n == last {
			stable++
		} else {
			last, stable = n, 0
		}
		time.Sleep(100 * time.Millisecond)
	}
	return last
}

// opsNoticeContents 这张订单的「收款待核对」运营提醒正文（按发出顺序）。
func (e *gwEnv) opsNoticeContents(orderNo string) []string {
	rows, err := globals.DB.Pool.Query(e.ctx, `SELECT subject || '｜' || content FROM notification_logs
		WHERE event = 'pay.duplicate' AND tenant_id = 0 AND content LIKE '%' || $1 || '%'
		  AND channel = (SELECT channel FROM notification_logs WHERE event = 'pay.duplicate' AND tenant_id = 0 AND content LIKE '%' || $1 || '%' ORDER BY id LIMIT 1)
		ORDER BY id`, orderNo)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

// ---------------- 新 P1-1 组合支付回退：谁建的谁收拾 ----------------

// 两个标签页：标签页 1「余额+a」冻了 30、正在向 a 下 58 的单；这一会儿标签页 2 用 b 下了 58 的单、码交给了客户，
// 顺手关掉了标签页 1 的单。标签页 1 复查发现自己的单被关了：只关自己的单（已经关了），冻结的 30 正撑着标签页 2
// 交出去的码，不退、不碰别的单，回「金额变了、请刷新」。客户照标签页 2 的码付了 58：订单付清。
// （原来回退按整单口径：30 全退、金额 ≠ 88 的单全关，B 被关，客户付的 58 记成没算进订单，订单还待支付。）
func TestCombinedAbort_OtherTabsDeliveredCodeKept(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_r2n1_a"), e.newSwPay("t_r2n1_b")
	oid := e.newOrder("88")
	e.seedCash("30")
	var r2 *order.PayOrderResp
	var rc2 int
	a.mu.Lock()
	a.onCreate = func() { r2, rc2 = e.payWith(b.name, oid) }
	a.mu.Unlock()
	_, rc1, body1 := e.payWithBody("balance+"+a.name, oid)
	if r2 == nil || rc2 != code.OrderSuccess || r2.PayStatus != "pending" || r2.PaymentNo == "" || r2.Amount != "58.00" {
		t.Fatalf("前提：标签页 2 在标签页 1 向 a 下单时拿到 58 的码：code=%d %+v", rc2, r2)
	}
	pb := r2.PaymentNo
	if rc1 != code.OrderPayFailed || !strings.Contains(body1, "请刷新") {
		t.Fatalf("标签页 1 应回「金额变了、请刷新」：code=%d body=%s", rc1, body1)
	}
	if e.paymentStatus(pb) != 0 || e.orderPaidAmount(oid) != "30.00" || e.cashBalance() != "0.00" {
		t.Fatalf("标签页 2 的码和撑着它的冻结不该动：B=%d paid=%s 余额=%s", e.paymentStatus(pb), e.orderPaidAmount(oid), e.cashBalance())
	}
	if !handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "58.00") || e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.duplicateOf(pb) != "" {
		t.Fatalf("客户照交给他的码付了 58，订单应付清：status=%d paid=%s dup_reason=%q", e.orderStatus(oid), e.orderPaidAmount(oid), e.duplicateReason(pb))
	}
}

// 组合支付下单失败只退自己这次冻结的：标签页 1 冻 30、拿到 58 的 A 码；之后余额多了 20，标签页 2「余额+b」冻 20、
// 向 b 下 38 的单失败——只退标签页 2 冻的 20、只关它自己的 B；标签页 1 的冻结和 A 原样，客户付 A 的 58 照常入账。
// （原来回退把 30+20 全退、把金额 ≠ 88 的 A 也关了，客户付的 58 记成没算进订单。）
func TestCombinedCreateFails_ReleasesOnlyOwnHold(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_r2n1f_a"), e.newSwPay("t_r2n1f_b")
	oid := e.newOrder("88")
	e.seedCash("30")
	r1, rc1 := e.payWith("balance+"+a.name, oid)
	if rc1 != code.OrderSuccess || r1.Amount != "58.00" {
		t.Fatalf("前提：标签页 1 冻 30、拿到 58 的码：code=%d %+v", rc1, r1)
	}
	pa := r1.PaymentNo
	e.addCash("20")
	b.setCreateErr(errors.New("gateway 502"))
	if _, rc := e.payWith("balance+"+b.name, oid); rc != code.OrderPayFailed {
		t.Fatalf("前提：b 下单失败：code=%d", rc)
	}
	if e.paymentStatus(pa) != 0 || e.orderPaidAmount(oid) != "30.00" || e.cashBalance() != "20.00" {
		t.Fatalf("只退标签页 2 自己冻的 20，A 和 30 不动：A=%d paid=%s 余额=%s", e.paymentStatus(pa), e.orderPaidAmount(oid), e.cashBalance())
	}
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "58.00") || e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" {
		t.Fatalf("客户付 A 的 58 应入账付清：status=%d paid=%s reason=%q", e.orderStatus(oid), e.orderPaidAmount(oid), e.duplicateReason(pa))
	}
}

// ---------------- 新 P1-2 网关明说「没有这笔单」 ----------------

// 客户点了易支付没去付（易支付那边根本没有这笔单），订单过期：插件查单把「订单号不存在」认成 ErrTradeNotExist（见
// plugins/payment 的 TestEpayQuery_OrderNotExist_IsTradeNotExist），超时任务第一轮就取消、退回冻结的 30，不发提醒。
// （原来按「暂时查不清」挂 24 小时、冻结的余额一直扣着，满 24 小时取消时还发一条「收款待核对」。）
func TestCancelExpiredOrders_TradeNotExist_CancelsFirstRound(t *testing.T) {
	e := newGwEnv(t)
	ep := e.newSwPay("t_r2n2_epay")
	oid := e.newOrder("88")
	e.seedCash("30")
	r, rc := e.payWith("balance+"+ep.name, oid)
	if rc != code.OrderSuccess || r.PaymentNo == "" {
		t.Fatalf("前提：冻 30、易支付 58 下单：code=%d %+v", rc, r)
	}
	ep.setQueryErr(fmt.Errorf(`%w: epay query: 查询失败: {"code":-1,"msg":"订单号不存在"}`, plugin.ErrTradeNotExist))
	e.expireOrder(oid, "11 minutes")
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 2 || e.cashBalance() != "30.00" || e.paymentStatus(r.PaymentNo) != 3 {
		t.Fatalf("网关明说没有这笔单，第一轮就该取消、退回 30：status=%d 余额=%s 支付单=%d", e.orderStatus(oid), e.cashBalance(), e.paymentStatus(r.PaymentNo))
	}
	if n := e.opsNoticeCount(e.orderNo(oid)); n != 0 {
		t.Fatalf("明确没付不该发「收款待核对」，发了 %d 条", n)
	}
}

// ---------------- 新 P1-3 余额付清按锁内金额 ----------------

// 标签页 2 点「余额支付」，开头读到还差 88，要先问 a 上开着的旧单；这几秒里标签页 1 用「余额+b」冻了 30、开了 58 的 B，
// 客户又充值了 100。标签页 2 锁内发现还差的已经是 58：不扣，回「金额变了、请刷新」。客户刷新后再点余额：扣 58、
// 订单付清 88、余额剩 42、B 关掉，「已付」回包的金额是订单应付 88。
// （原来按锁外的 88 扣：订单 paid_amount=118，多扣的 30 不会退。）
func TestBalancePay_AmountChangedInLock_RefusedThenRetryPays(t *testing.T) {
	e := newGwEnv(t)
	a := e.newHookQueryPay("t_r2n4_a")
	b := e.newSwPay("t_r2n4_b")
	oid := e.newOrder("88")
	e.mustPend(a.name, oid)
	e.seedCash("30")
	var r1 *order.PayOrderResp
	var rc1 int
	a.hmu.Lock()
	a.onQuery = func() {
		r1, rc1 = e.payWith("balance+"+b.name, oid)
		e.addCash("100")
	}
	a.hmu.Unlock()
	_, rc2, body2 := e.payWithBody("balance", oid)
	if r1 == nil || rc1 != code.OrderSuccess || r1.Amount != "58.00" {
		t.Fatalf("前提：标签页 1 冻 30、拿到 58 的 B：code=%d %+v", rc1, r1)
	}
	pb := r1.PaymentNo
	if rc2 != code.OrderPayFailed || !strings.Contains(body2, "请刷新") {
		t.Fatalf("锁内还差的变了，应回「金额变了、请刷新」：code=%d body=%s", rc2, body2)
	}
	if e.orderStatus(oid) != 0 || e.orderPaidAmount(oid) != "30.00" || e.cashBalance() != "100.00" || e.paymentStatus(pb) != 0 {
		t.Fatalf("不该扣：status=%d paid=%s 余额=%s B=%d", e.orderStatus(oid), e.orderPaidAmount(oid), e.cashBalance(), e.paymentStatus(pb))
	}
	r3, rc3 := e.payWith("balance", oid)
	if rc3 != code.OrderSuccess || r3.PayStatus != "paid" || r3.Amount != "88.00" || r3.PayMethod != "balance" {
		t.Fatalf("刷新后再付应付清、回包金额是订单应付 88：code=%d %+v", rc3, r3)
	}
	if e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.cashBalance() != "42.00" || e.paymentStatus(pb) != 3 {
		t.Fatalf("只扣 58：status=%d paid=%s 余额=%s B=%d", e.orderStatus(oid), e.orderPaidAmount(oid), e.cashBalance(), e.paymentStatus(pb))
	}
}

// ---------------- 新 P2-1 复用旧单 / 回同一张码之前，也问同渠道别的单 ----------------

// 客户在手机上用 a 的另一种产品开了 P2 并付了、回调没到；回到电脑上再点 a，本来会复用电脑那张 P1：
// 复用之前先问 P2 的网关——已付就当场入账、回已付，不再把 P1 的码交给客户。
// （原来复用时不问同渠道的单，P2 被直接关掉、客户又拿到一张码。）
func TestPayOrder_ReuseSameChannel_ProbesOtherProductFirst(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_r2n3_a")
	oid := e.newOrder("88")
	p1 := e.mustPend(a.name, oid)
	p2 := e.insertPending(oid, a.name, "88")
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('pay_product', 'h5', 'issued_at', NOW()) WHERE payment_no = $1`, p2); err != nil {
		t.Fatal(err)
	}
	a.setPaid(p2, "88.00")
	r, rc := e.payWith(a.name, oid)
	if !a.wasQueried(p2) || rc != code.OrderSuccess || r.PayStatus != "paid" || r.PaymentNo != p2 {
		t.Fatalf("复用 P1 之前应先问 P2、查到已付回已付：问过 P2=%v code=%d %+v", a.wasQueried(p2), rc, r)
	}
	if e.orderStatus(oid) != 1 || e.paymentStatus(p2) != 1 || e.paymentStatus(p1) != 3 {
		t.Fatalf("P2 入账付清、P1 关掉：order=%d P2=%d P1=%d", e.orderStatus(oid), e.paymentStatus(p2), e.paymentStatus(p1))
	}
}

// 当面付码还有效、本来回同一张码：同渠道别的产品的单已付，先问它、入账、回已付。
func TestPayOrder_FreshCodeReturn_ProbesOtherProductFirst(t *testing.T) {
	e := newGwEnv(t)
	fake := newFreshPay(t, e, "t_r2n3_fresh")
	oid := e.newOrder("88")
	r1 := e.payScene(fake.name, oid, "alipay")
	p2 := e.insertPending(oid, fake.name, "88")
	fake.mu.Lock()
	fake.paid[p2] = "88.00"
	fake.mu.Unlock()
	r2, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: fake.name, Scene: strp("alipay")})
	if rc != code.OrderSuccess || r2.PayStatus != "paid" || r2.PaymentNo != p2 {
		t.Fatalf("回同一张码之前应先问 P2、查到已付回已付：code=%d %+v", rc, r2)
	}
	if e.orderStatus(oid) != 1 || e.paymentStatus(r1.PaymentNo) != 3 {
		t.Fatalf("订单由 P2 付清、码那张关掉：order=%d 码=%d", e.orderStatus(oid), e.paymentStatus(r1.PaymentNo))
	}
}

// ---------------- 新 P2-2 组合支付锁内发现余额够整单 ----------------

// 开头余额 30 < 88 走组合支付，问旧单网关的这几秒里充值 100 到账：锁内余额够整单，直接按余额付清（回已付、
// pay_method=balance、余额剩 42），不再「把整单冻了、回订单已支付、订单其实还待支付」。
func TestCombinedHold_BalanceNowCoversAll_PaysByBalance(t *testing.T) {
	e := newGwEnv(t)
	a := e.newHookQueryPay("t_r2n5_a")
	b := e.newSwPay("t_r2n5_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	a.hmu.Lock()
	a.onQuery = func() { e.addCash("100") }
	a.hmu.Unlock()
	r, rc := e.payWith("balance+"+b.name, oid)
	if rc != code.OrderSuccess || r.PayStatus != "paid" || r.PayMethod != "balance" || r.Amount != "88.00" {
		t.Fatalf("余额够整单应直接付清：code=%d %+v", rc, r)
	}
	if e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.cashBalance() != "42.00" || b.createCount() != 0 || e.paymentStatus(pa) != 3 {
		t.Fatalf("订单付清、扣 88、不向 b 下单、A 关掉：status=%d paid=%s 余额=%s b 下单 %d 次 A=%d",
			e.orderStatus(oid), e.orderPaidAmount(oid), e.cashBalance(), b.createCount(), e.paymentStatus(pa))
	}
}

// ---------------- 新 P2-3 「已付」回包的金额 ----------------

// 组合支付冻了 30、向 B 下单时 A 的整单 88 到了：「已付」回包的 amount 是订单应付 88，不是冻结后的差额 58。
func TestPayOrder_PaidResponse_AmountIsOrderTotal(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_r2p3_a"), e.newSwPay("t_r2p3_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	b.mu.Lock()
	b.onCreate = func() { handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") }
	b.mu.Unlock()
	r, rc := e.payWith("balance+"+b.name, oid)
	if rc != code.OrderSuccess || r.PayStatus != "paid" || r.Amount != "88.00" {
		t.Fatalf("「已付」回包的 amount 应是订单应付 88：code=%d %+v", rc, r)
	}
}

// ---------------- 新 P2-4 超时任务的提醒 ----------------

// 网关说已付、这边入不了账（金额对不上）的过期订单：超时任务每轮都查，但「收款待核对」只在第一次发一条；
// 过期满 24 小时放弃时再发一条，说的是「网关说已付、入不了账」，不是「查不了单」，也不拼原始报错。
// （原来两个去重键各 1 小时一条，一天最多约 48 条；放弃那条说「查不了网关、晚到的回调会自动入账」。）
func TestCancelExpiredOrders_PaidNotSettled_NoticesOnceThenOnGiveUp(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_r2p4_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setPaid(pa, "87.00")
	no := e.orderNo(oid)
	for _, ago := range []string{"1 minute", "2 hours", "10 hours"} {
		e.expireOrder(oid, ago)
		order_service.CancelExpiredOrders(e.ctx)
	}
	if e.orderStatus(oid) != 0 {
		t.Fatalf("网关说已付、没满 24 小时不该取消：status=%d", e.orderStatus(oid))
	}
	if n := e.opsNoticeCount(no); n != 1 {
		t.Fatalf("查了三轮，「收款待核对」应只发 1 条，发了 %d 条：%q", n, e.opsNoticeContents(no))
	}
	e.expireOrder(oid, "25 hours")
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 2 {
		t.Fatalf("过期满 24 小时应取消：status=%d", e.orderStatus(oid))
	}
	if n := e.opsNoticeCount(no); n != 2 {
		t.Fatalf("放弃时再发 1 条，共 2 条，得到 %d 条：%q", n, e.opsNoticeContents(no))
	}
	last := e.opsNoticeContents(no)[1]
	if !strings.Contains(last, "查单显示已付") || strings.Contains(last, "无法向支付渠道查单") || strings.Contains(last, "自动入账") {
		t.Fatalf("放弃那条应说「支付渠道查单显示已付、入不了账」：%s", last)
	}
}

// 暂时查不清（网络报错）满 24 小时放弃：提醒说「一直查不清」，不把原始报错（内部地址等）拼进正文。
func TestCancelExpiredOrders_UnclearGiveUp_NoRawError(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_r2p4u_a")
	oid := e.newOrder("88")
	e.mustPend(a.name, oid)
	a.setQueryErr(errors.New("dial tcp 10.9.8.7:443: i/o timeout"))
	e.expireOrder(oid, "25 hours")
	order_service.CancelExpiredOrders(e.ctx)
	no := e.orderNo(oid)
	if e.orderStatus(oid) != 2 || e.opsNoticeCount(no) != 1 {
		t.Fatalf("应取消并发 1 条提醒：status=%d 提醒 %d 条", e.orderStatus(oid), e.opsNoticeCount(no))
	}
	msg := e.opsNoticeContents(no)[0]
	if strings.Contains(msg, "10.9.8.7") || strings.Contains(msg, "dial tcp") || !strings.Contains(msg, "查不清") {
		t.Fatalf("提醒不该带原始报错、应说查不清：%s", msg)
	}
}

// ---------------- 新 P2-6 超时任务不叠跑 ----------------

// 上一轮超时任务还卡在查网关（网关不回）时，下一轮（定时器或后台补跑）直接跳过，不会两轮一起查同一张单。
func TestCancelExpiredOrders_NotReentrant(t *testing.T) {
	e := newGwEnv(t)
	a := e.newHookQueryPay("t_r2p6_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.expireOrder(oid, "1 minute")
	started := make(chan struct{})
	a.hmu.Lock()
	a.block = make(chan struct{})
	blk := a.block
	a.onQuery = func() { close(started) }
	a.hmu.Unlock()
	done := make(chan struct{})
	go func() { order_service.CancelExpiredOrders(e.ctx); close(done) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("前提：第一轮应在查 A")
	}
	second := make(chan int64, 1)
	go func() { second <- order_service.CancelExpiredOrders(e.ctx) }()
	select {
	case n := <-second:
		if n != 0 {
			t.Fatalf("第二轮应跳过，取消了 %d 张", n)
		}
	case <-time.After(5 * time.Second):
		close(blk)
		<-done
		t.Fatal("第二轮应立刻跳过，却在等第一轮")
	}
	a.mu.Lock()
	queried := 0
	for _, q := range a.queries {
		if q == pa {
			queried++
		}
	}
	a.mu.Unlock()
	close(blk)
	<-done
	if queried > 1 {
		t.Fatalf("A 被两轮一起查了 %d 次", queried)
	}
	if e.orderStatus(oid) != 2 {
		t.Fatalf("第一轮查完（没付）应取消：status=%d", e.orderStatus(oid))
	}
}

// ---------------- 第一轮 RV1b 的改写：两张都被付了 ----------------

// 组合支付换渠道的正常时序：B（58）交给了客户，之后 A（整单 88）晚到、B 也付了。A 退回冻结的 30、付清订单；
// B 记成重复收款，客户对 B 申请退回余额、管理员审批通过后订单仍已支付，客户余额 = 30（冻结退回）+ 58（B 退款）。
// （复核员 RV1c 改写；B 先到、A 晚到的另一种先后见 TestCombinedSwitch_NewPaidThenOldLate_DuplicateRefundKeepsOrder。）
func TestCombinedSwitch_OldFullLateThenNewPaid_RefundNewKeepsOrder(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a, b := e.newSwPay("t_r2c_a"), e.newSwPay("t_r2c_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	r, rc := e.payWith("balance+"+b.name, oid)
	if rc != code.OrderSuccess || r.PayStatus != "pending" || r.Amount != "58.00" {
		t.Fatalf("前提：B（58）下成并交给客户：code=%d %+v", rc, r)
	}
	pb := r.PaymentNo
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || !handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "58.00") {
		t.Fatal("两笔回调都应应答成功")
	}
	if e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.duplicateOf(pa) != "" ||
		e.duplicateReason(pb) != order_service.DupReasonOrderPaid || !strings.Contains(e.duplicateOf(pb), pa) || e.cashBalance() != "30.00" {
		t.Fatalf("A 付清订单、30 退回；B 记重复收款：status=%d paid=%s B reason=%q 余额=%s",
			e.orderStatus(oid), e.orderPaidAmount(oid), e.duplicateReason(pb), e.cashBalance())
	}
	rm := "balance"
	if _, rrc := Get().CreateRefund(e.ctx, e.reqCtx(""), &payment.CreateRefundReq{PaymentId: e.paymentID(pb), RefundAmount: "58", Reason: "多收", RefundMethod: &rm}); rrc != code.RefundSuccess {
		t.Fatalf("客户对 B 申请退款应成功，得到 %d", rrc)
	}
	var rid int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT id FROM refunds WHERE payment_id = $1`, e.paymentID(pb)).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	if _, arc := Get().AdminApproveRefund(e.ctx, e.reqCtx(""), &payment.AdminApproveRefundReq{Id: rid}); arc != code.RefundSuccess {
		t.Fatalf("审批应通过，得到 %d", arc)
	}
	if e.orderStatus(oid) != 1 || e.paymentStatus(pb) != 4 || e.cashBalance() != "88.00" {
		t.Fatalf("退 B 只退钱：订单仍已支付、B 已退款、余额 = 30 + 58：status=%d B=%d 余额=%s", e.orderStatus(oid), e.paymentStatus(pb), e.cashBalance())
	}
}

// 「永远查不清」放行会不会被利用：a 插件临时停用 → 客户换 b（A 不问网关就关、发提醒）→ a 重新启用 → 客户其实付了的 A 回调晚到。
// A 照收、订单还差 88 就入账（B 关掉）；客户再付 B 记成重复收款、可退。没有钱丢、没有多开通。（复核员 RV2P4 改写）
func TestPluginOffThenOn_LateOldMoneyKept(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_r2p4o_a"), e.newSwPay("t_r2p4o_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	if err := e.pm.SetEnabled(e.ctx, a.name, false); err != nil {
		t.Fatal(err)
	}
	r, rc := e.payWith(b.name, oid)
	if rc != code.OrderSuccess || r.PaymentNo == "" || e.paymentStatus(pa) != 3 {
		t.Fatalf("前提：插件停用时换 b 放行、A 关掉：code=%d A=%d", rc, e.paymentStatus(pa))
	}
	if err := e.pm.SetEnabled(e.ctx, a.name, true); err != nil {
		t.Fatal(err)
	}
	okA := handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00")
	okB := handleGatewayPaid(e.ctx, b.name, r.PaymentNo, "T"+r.PaymentNo, "88.00")
	if !okA || !okB || e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.duplicateOf(pa) != "" ||
		e.duplicateReason(r.PaymentNo) != order_service.DupReasonOrderPaid {
		t.Fatalf("A 应入账付清订单、B 记重复收款：A 回调=%v B 回调=%v status=%d paid=%s B reason=%q",
			okA, okB, e.orderStatus(oid), e.orderPaidAmount(oid), e.duplicateReason(r.PaymentNo))
	}
}
