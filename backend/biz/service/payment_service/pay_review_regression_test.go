package payment_service

// 2.6.3.1 路 1 付款 · 复核（第一轮）指出的问题的回归用例：组合支付换渠道时旧单被付（P0-1）、同渠道旧单查不清（P1-1）、
// 已关闭的组合支付旧单晚到的整单钱（P1-2）、锁内复查金额（P1-3）、取消 / 超时 / 改价关单前查网关（P1-4）、
// 插件停用或查不了单（P1-5），以及补单 / 退款 / 提醒的几处小问题（P2）。
// 用的是 pay_switch_channel_test.go 里的假渠道 swPay（进程内，不连外网）。要测试库。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

func (e *gwEnv) paymentAmount(no string) string {
	var s string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT amount::numeric(20,2)::text FROM payments WHERE payment_no = $1`, no).Scan(&s)
	return s
}

func (e *gwEnv) paymentRemark(no string) string {
	var s string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(remark, '') FROM payments WHERE payment_no = $1`, no).Scan(&s)
	return s
}

func (e *gwEnv) duplicateReason(no string) string {
	var s string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(extra->>'duplicate_reason', '') FROM payments WHERE payment_no = $1`, no).Scan(&s)
	return s
}

func (e *gwEnv) expireOrder(oid int64, ago string) {
	e.t.Helper()
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE orders SET expires_at = NOW() - $2::interval WHERE id = $1`, oid, ago); err != nil {
		e.t.Fatal(err)
	}
}

// cleanRefunds 用例里建的退款单（gwEnv 的清理只删支付单，退款单挂着外键）。
func (e *gwEnv) cleanRefunds() {
	e.t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM refunds WHERE tenant_id = $1`, e.tenantID)
	})
}

// ---------------- P0-1 / P1-2 组合支付换渠道 ----------------

// 组合支付换渠道：查过 A（没付）→ 冻余额 30 → 向 B 下单的这一会儿客户在 A 上付了整单 88、回调到了。
// A 的 88 正好是整单应付：退回冻结的 30、订单由 A 付清；B 的码不交给客户，回「已付」并带上真正付钱的渠道。
func TestCombinedSwitch_OldPaidDuringNewCreate_SettlesAndReleasesHeld(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rv1_a"), e.newSwPay("t_rv1_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	var cbOK bool
	b.mu.Lock()
	b.onCreate = func() { cbOK = handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") }
	b.mu.Unlock()

	r, rc := e.payWith("balance+"+b.name, oid)
	if !cbOK {
		t.Fatal("A 的整单 88 应入账")
	}
	if rc != code.OrderSuccess || r.PayStatus != "paid" || r.PayUrl != "" || r.PayMethod != a.name || r.PaymentNo != pa {
		t.Fatalf("下单期间订单被 A 付清：应回已付、pay_method=%s、不给 B 的码，得到 code=%d %+v", a.name, rc, r)
	}
	if e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.duplicateOf(pa) != "" {
		t.Fatalf("订单应由 A 付清 88：status=%d paid=%s dup=%q", e.orderStatus(oid), e.orderPaidAmount(oid), e.duplicateOf(pa))
	}
	if b := e.cashBalance(); b != "30.00" {
		t.Fatalf("冻结的 30 应退回余额，余额=%s", b)
	}
	if e.pendingCount(oid) != 0 {
		t.Fatalf("B 不该留着待支付，还有 %d 张", e.pendingCount(oid))
	}
}

// 组合支付换渠道（正常时序）：A 查过没付 → 冻 30、B 下 58 成功 → A 被关。客户之后在还开着的 A 页面上付了整单 88：
// 订单还没付清，88 正好是整单应付——退回冻结的 30、照常入账、关 B（原来 88 ≠ 还差的 58，永远拒收）。
func TestGatewayPaid_CombinedSwitch_LateOldFullAmount_SettlesAndReleasesHeld(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rv9_a"), e.newSwPay("t_rv9_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	r, rc := e.payWith("balance+"+b.name, oid)
	if rc != code.OrderSuccess || e.paymentStatus(pa) != 3 || r.Amount != "58.00" {
		t.Fatalf("前提：B（差额 58）下成、A 关掉：code=%d A=%d %+v", rc, e.paymentStatus(pa), r)
	}
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") {
		t.Fatal("A 的整单 88 应入账")
	}
	if e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.cashBalance() != "30.00" {
		t.Fatalf("应由 A 付清、退回冻结的 30：status=%d paid=%s 余额=%s", e.orderStatus(oid), e.orderPaidAmount(oid), e.cashBalance())
	}
	if e.paymentStatus(r.PaymentNo) != 3 {
		t.Fatalf("B 应关掉，得到 %d", e.paymentStatus(r.PaymentNo))
	}
}

// 组合支付换渠道后客户先付了 B（58，订单由 余额30+B58 付清），A 的 88 才晚到：A 记成重复收款（duplicate_of 指向付清订单的单）、
// 发运营提醒；对 A 退款只退这笔钱，订单不变成已退款（原来 A 没打标记，退 A 走普通分支把订单置已退款）。
func TestCombinedSwitch_NewPaidThenOldLate_DuplicateRefundKeepsOrder(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a, b := e.newSwPay("t_rv1b_a"), e.newSwPay("t_rv1b_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	r, rc := e.payWith("balance+"+b.name, oid)
	if rc != code.OrderSuccess || r.PaymentNo == "" || r.Amount != "58.00" {
		t.Fatalf("前提：B（58）下成：code=%d %+v", rc, r)
	}
	pb := r.PaymentNo
	if !handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "58.00") || e.orderStatus(oid) != 1 {
		t.Fatal("前提：B 付清订单")
	}
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.paymentStatus(pa) != 1 {
		t.Fatal("A 的 88 收到了，应记下来")
	}
	if !strings.Contains(e.duplicateOf(pa), pb) || e.duplicateReason(pa) != order_service.DupReasonOrderPaid || e.duplicateOf(pb) != "" {
		t.Fatalf("A 应标重复收款（duplicate_of 含 %s）、B 不标：A dup=%q reason=%q B dup=%q", pb, e.duplicateOf(pa), e.duplicateReason(pa), e.duplicateOf(pb))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("应发重复收款运营提醒")
	}
	rm := "original"
	if _, rrc := Get().CreateRefund(e.ctx, e.reqCtx(""), &payment.CreateRefundReq{PaymentId: e.paymentID(pa), RefundAmount: "88", Reason: "多收", RefundMethod: &rm}); rrc != code.RefundSuccess {
		t.Fatalf("客户对 A 申请退款应成功，得到 %d", rrc)
	}
	var rid int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `UPDATE refunds SET status = 3, completed_at = NOW() WHERE payment_id = $1 RETURNING id`, e.paymentID(pa)).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	applyRefundSideEffects(e.ctx, rid)
	if st := e.orderStatus(oid); st != 1 {
		t.Fatalf("退的是多收的 A，订单应仍是已支付，得到 status=%d", st)
	}
}

// 组合支付冻了 30、开着 58 的 B；一张按旧金额 100 建的单（别的标签页、改价前留下的）被付了：既不是还差的 58，也不是整单 88，
// 不算进订单、标 duplicate_of（原因金额对不上）、发提醒；这张单客户能直接申请退款（原来订单待支付时一律不让退），
// 订单到点照常超时取消、冻结的 30 退回（原来名下有成功的外部支付单就永远取消不了，余额卡死）。
func TestGatewayPaid_PendingOrder_AmountMismatch_RefundableAndOrderTimesOut(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a, b := e.newSwPay("t_rvm_a"), e.newSwPay("t_rvm_b")
	oid := e.newOrder("88")
	e.seedCash("30")
	if _, rc := e.payWith("balance+"+b.name, oid); rc != code.OrderSuccess {
		t.Fatalf("前提：组合支付下单 code=%d", rc)
	}
	po := e.insertPending(oid, a.name, "100")
	if !handleGatewayPaid(e.ctx, a.name, po, "T"+po, "100.00") || e.paymentStatus(po) != 1 {
		t.Fatal("100 收到了，应记下来")
	}
	if e.orderStatus(oid) != 0 || e.duplicateReason(po) != order_service.DupReasonAmountMismatch {
		t.Fatalf("金额对不上不该算进订单：order=%d reason=%q", e.orderStatus(oid), e.duplicateReason(po))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("应发收款待核对提醒")
	}
	rm := "original"
	if _, rrc := Get().CreateRefund(e.ctx, e.reqCtx(""), &payment.CreateRefundReq{PaymentId: e.paymentID(po), RefundAmount: "100", Reason: "多收", RefundMethod: &rm}); rrc != code.RefundSuccess {
		t.Fatalf("没算进订单的那笔应能申请退款，得到 %d", rrc)
	}
	e.expireOrder(oid, "1 minute")
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 2 || e.cashBalance() != "30.00" {
		t.Fatalf("订单应超时取消、冻结的 30 退回：status=%d 余额=%s", e.orderStatus(oid), e.cashBalance())
	}
}

// ---------------- P1-1 同渠道旧单查不清 ----------------

// 同一渠道换成组合支付（新单金额变成差额）：旧单 A 查单报网络错误，原来「按没付处理」把 A 关掉，A 晚到的 88 就对不上了。
// 现在和换渠道一样：A 刚发过码、暂时查不清 → 回 60712 不让换；A 原样留着，晚到的钱照常入账。
func TestPayOrder_SameChannelCombined_OldQueryFails_Refused(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_rv2_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	a.setQueryErr(errors.New("dial tcp 198.51.100.1:443: i/o timeout"))

	c := e.reqCtx("")
	_, rc := order_service.Get().PayOrder(e.ctx, c, &order.PayOrderReq{Id: oid, PayMethod: "balance+" + a.name})
	if rc != code.OrderPrevPaymentPending || !strings.Contains(string(c.Response.Body()), `"prev_payment_no":"`+pa+`"`) {
		t.Fatalf("A 查不清应回 60712 并带上 A 的单号：code=%d body=%s", rc, c.Response.Body())
	}
	if e.paymentStatus(pa) != 0 || e.cashBalance() != "30.00" || a.createCount() != 1 {
		t.Fatalf("不让换时 A 原样、不冻余额、不新下单：A=%d 余额=%s 下单 %d 次", e.paymentStatus(pa), e.cashBalance(), a.createCount())
	}
	a.setQueryErr(nil)
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatalf("A 晚到的 88 应入账：order=%d", e.orderStatus(oid))
	}
}

// ---------------- P1-3 锁内复查金额 ----------------

// 同一客户两个标签页：这边要用 b 付 88（锁外读的还差 88），出计划的那一刻另一边用「余额+c」冻了 30、开了 58 的 c。
// 这边锁内看到只差 58：按 58 建单下单（原来按锁外的 88），付了以后订单正好付清。
func TestPayOrder_LockRecheck_UsesInLockRemaining(t *testing.T) {
	e := newGwEnv(t)
	b, c := e.newSwPay("t_rv3_b"), e.newSwPay("t_rv3_c")
	oid := e.newOrder("88")
	e.seedCash("30")
	var pc string
	b.mu.Lock()
	b.onPlan = func() {
		r2, rc2 := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: "balance+" + c.name})
		if rc2 != code.OrderSuccess || r2.Amount != "58.00" {
			t.Errorf("前提：另一个标签页冻 30、开 58：code=%d %+v", rc2, r2)
		}
		pc = r2.PaymentNo
	}
	b.mu.Unlock()
	r, rc := e.payWith(b.name, oid)
	if rc != code.OrderSuccess || r.Amount != "58.00" || e.paymentAmount(r.PaymentNo) != "58.00" {
		t.Fatalf("锁内只差 58，应按 58 建单：code=%d 回的金额=%s 支付单金额=%s", rc, r.Amount, e.paymentAmount(r.PaymentNo))
	}
	if !handleGatewayPaid(e.ctx, b.name, r.PaymentNo, "T"+r.PaymentNo, "58.00") || e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" {
		t.Fatalf("付了 58 订单应付清：status=%d paid=%s", e.orderStatus(oid), e.orderPaidAmount(oid))
	}
	if pc != "" && e.paymentStatus(pc) != 3 {
		t.Fatalf("另一个标签页的 c 应关掉，得到 %d", e.paymentStatus(pc))
	}
}

// ---------------- P1-4 取消 / 超时 / 改价关单前查网关 ----------------

// 换渠道被 60712 挡住以后客户去取消订单：同样先问 A，暂时查不清就不让取消（原来直接关 A，A 的钱回调进来被拒）。
func TestCancelOrder_OldQueryFails_Refused(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rv4_a"), e.newSwPay("t_rv4_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setQueryErr(errors.New("dial tcp: i/o timeout"))
	if _, rc := e.payWith(b.name, oid); rc != code.OrderPrevPaymentPending {
		t.Fatalf("前提：应回 60712，得到 %d", rc)
	}
	c := e.reqCtx("")
	_, crc := order_service.Get().CancelOrder(e.ctx, c, &order.CancelOrderReq{Id: oid})
	if crc != code.OrderPrevPaymentPending || e.orderStatus(oid) != 0 || e.paymentStatus(pa) != 0 {
		t.Fatalf("A 查不清不该让取消：code=%d order=%d A=%d", crc, e.orderStatus(oid), e.paymentStatus(pa))
	}
	if !strings.Contains(string(c.Response.Body()), `"prev_pay_method":"`+a.name+`"`) {
		t.Fatalf("60712 应带上原来那笔的渠道：%s", c.Response.Body())
	}
	a.setQueryErr(nil)
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatalf("A 的钱应入账：order=%d", e.orderStatus(oid))
	}
}

// 客户付了 A、回调还没到就去点取消：先查到 A 已付，当场入账，不取消（回订单已支付）。
func TestCancelOrder_OldPaidAtGateway_SettlesInsteadOfCancelling(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_rvc_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setPaid(pa, "88.00")
	_, crc := order_service.Get().CancelOrder(e.ctx, e.reqCtx(""), &order.CancelOrderReq{Id: oid})
	if crc != code.OrderAlreadyPaid || e.orderStatus(oid) != 1 || e.paymentStatus(pa) != 1 {
		t.Fatalf("A 已付应入账、不取消：code=%d order=%d A=%d", crc, e.orderStatus(oid), e.paymentStatus(pa))
	}
}

// 网关明说没付：照常取消，A 关掉。
func TestCancelOrder_OldNotPaid_Cancels(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_rvc2_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	if _, crc := order_service.Get().CancelOrder(e.ctx, e.reqCtx(""), &order.CancelOrderReq{Id: oid}); crc != code.OrderSuccess {
		t.Fatalf("A 没付应能取消，得到 %d", crc)
	}
	if e.orderStatus(oid) != 2 || e.paymentStatus(pa) != 3 {
		t.Fatalf("订单取消、A 关掉：order=%d A=%d", e.orderStatus(oid), e.paymentStatus(pa))
	}
}

// 超时任务：A 回调丢了、其实付了 → 查到已付，当场入账，不取消。
func TestCancelExpiredOrders_PaidAtGateway_Settles(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_rvt1_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setPaid(pa, "88.00")
	e.expireOrder(oid, "1 minute")
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 1 || e.paymentStatus(pa) != 1 || e.duplicateOf(pa) != "" {
		t.Fatalf("A 已付应入账、订单付清：order=%d A=%d dup=%q", e.orderStatus(oid), e.paymentStatus(pa), e.duplicateOf(pa))
	}
}

// 超时任务：A 暂时查不清 → 这一轮先不取消、下一轮再查；订单过期超过 24 小时仍查不清 → 取消、发运营提醒。
func TestCancelExpiredOrders_Unclear_WaitsThenCancelsAfter24h(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_rvt2_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setQueryErr(errors.New("dial tcp: i/o timeout"))
	e.expireOrder(oid, "1 minute")
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 0 || e.paymentStatus(pa) != 0 {
		t.Fatalf("查不清这一轮不该取消：order=%d A=%d", e.orderStatus(oid), e.paymentStatus(pa))
	}
	e.expireOrder(oid, "25 hours")
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 2 || e.paymentStatus(pa) != 3 {
		t.Fatalf("过期超过 24 小时仍查不清应取消：order=%d A=%d", e.orderStatus(oid), e.paymentStatus(pa))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("查不清就取消了，应发运营提醒")
	}
}

// 超时任务：A 的插件停用了（永远查不清）→ 不等，照常取消，发运营提醒。
func TestCancelExpiredOrders_PluginOff_CancelsWithNotice(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_rvt3_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	if err := e.pm.SetEnabled(e.ctx, a.name, false); err != nil {
		t.Fatal(err)
	}
	e.expireOrder(oid, "1 minute")
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 2 || e.paymentStatus(pa) != 3 {
		t.Fatalf("插件停用应照常取消：order=%d A=%d", e.orderStatus(oid), e.paymentStatus(pa))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("查不了单就取消了，应发运营提醒")
	}
}

// ---------------- P1-5 永远查不清 / 暂时查不清 ----------------

// A 的插件被停用：这张订单原来在整个有效期内用任何方式都付不了（60712，等 2 小时放行，而订单默认 2 小时过期）。
// 现在插件停用算「永远查不清」：直接放行换 B，A 关掉，发运营提醒（真有人付了 A，晚到的钱入账或记成重复收款）。
func TestPayOrder_OldPluginOff_SwitchesWithOpsNotice(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rv5_a"), e.newSwPay("t_rv5_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	if err := e.pm.SetEnabled(e.ctx, a.name, false); err != nil {
		t.Fatal(err)
	}
	pb := e.mustPend(b.name, oid)
	if e.paymentStatus(pa) != 3 || e.paymentStatus(pb) != 0 {
		t.Fatalf("A 的插件停了应放行换 B：A=%d B=%d", e.paymentStatus(pa), e.paymentStatus(pb))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("A 查不了单就关了，应发运营提醒")
	}
}

// 外部插件没声明能查单：同样算永远查不清，改用余额付直接放行。
func TestPayOrder_OldPluginCannotQuery_BalancePays(t *testing.T) {
	e := newGwEnv(t)
	e.useExtPay("t_rv5b_ext", nil)
	oid := e.newOrder("88")
	r, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: "t_rv5b_ext"})
	if rc != code.OrderSuccess || r.PaymentNo == "" {
		t.Fatalf("前提：code=%d %+v", rc, r)
	}
	e.seedCash("100")
	r2, rc2 := e.payWith("balance", oid)
	if rc2 != code.OrderSuccess || r2.PayStatus != "paid" || r2.PayMethod != "balance" || e.orderStatus(oid) != 1 {
		t.Fatalf("查不了单的旧单不该挡住余额付：code=%d %+v order=%d", rc2, r2, e.orderStatus(oid))
	}
	if e.paymentStatus(r.PaymentNo) != 3 {
		t.Fatalf("旧单应关掉，得到 %d", e.paymentStatus(r.PaymentNo))
	}
}

// 放行时间按这张单最后一次发码算（payments.extra.issued_at）：3 小时前建、刚刚复用重新下单的 A，查不清照样不让换
// （原来按 created_at 算，满 2 小时就放行关掉）。
func TestPayOrder_ReissuedOldPayment_UnclearWindowFromIssue(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rv8_a"), e.newSwPay("t_rv8_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET created_at = NOW() - interval '3 hours',
		extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('issued_at', NOW() - interval '3 hours') WHERE payment_no = $1`, pa); err != nil {
		t.Fatal(err)
	}
	if again := e.mustPend(a.name, oid); again != pa {
		t.Fatalf("前提：应复用 A，得到 %s", again)
	}
	a.setQueryErr(errors.New("dial tcp: i/o timeout"))
	if _, rc := e.payWith(b.name, oid); rc != code.OrderPrevPaymentPending || e.paymentStatus(pa) != 0 {
		t.Fatalf("A 刚重新发出付款页，查不清应回 60712：code=%d A=%d", rc, e.paymentStatus(pa))
	}
}

// 最后一次发码已经超过 30 分钟、暂时查不清：放行（不把客户卡住），A 关掉。
func TestPayOrder_UnclearAfterWindow_Switches(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rvw_a"), e.newSwPay("t_rvw_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET created_at = NOW() - interval '31 minutes',
		extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('issued_at', NOW() - interval '31 minutes') WHERE payment_no = $1`, pa); err != nil {
		t.Fatal(err)
	}
	a.setQueryErr(errors.New("dial tcp: i/o timeout"))
	pb := e.mustPend(b.name, oid)
	if e.paymentStatus(pa) != 3 || e.paymentStatus(pb) != 0 {
		t.Fatalf("发码超过 30 分钟查不清应放行：A=%d B=%d", e.paymentStatus(pa), e.paymentStatus(pb))
	}
}

// ---------------- P2 ----------------

// 订单付清以后被关掉的 B 其实也付了、回调丢了：管理员补单要能把它记下来（标重复收款），原来回 60806 不补。
func TestAdminSyncPayment_ClosedAfterOrderPaid_RecordsDuplicate(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rv6_a"), e.newSwPay("t_rv6_b")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "88")
	pb := e.insertPending(oid, b.name, "88")
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.paymentStatus(pb) != 3 {
		t.Fatal("前提：A 付清订单、B 被关")
	}
	b.setPaid(pb, "88.00")
	_, rc := Get().AdminSyncPayment(e.ctx, app.NewContext(1), &payment.AdminSyncPaymentReq{Id: e.paymentID(pb)})
	if rc != code.PaymentModSuccess || e.paymentStatus(pb) != 1 || !strings.Contains(e.duplicateOf(pb), pa) {
		t.Fatalf("补单应记下 B、标重复收款：code=%d B=%d dup=%q", rc, e.paymentStatus(pb), e.duplicateOf(pb))
	}
}

// 外部插件没声明能查单：补单明说「查不了单」，而不是回 60812「支付尚未完成」。
func TestAdminSyncPayment_PluginCannotQuery_SaysSo(t *testing.T) {
	e := newGwEnv(t)
	e.useExtPay("t_rv7_ext", nil)
	oid := e.newOrder("88")
	r, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: "t_rv7_ext"})
	if rc != code.OrderSuccess || r.PaymentNo == "" {
		t.Fatalf("前提：code=%d %+v", rc, r)
	}
	c := app.NewContext(1)
	_, src := Get().AdminSyncPayment(e.ctx, c, &payment.AdminSyncPaymentReq{Id: e.paymentID(r.PaymentNo)})
	if src != code.PaymentGatewayCallFailed || !strings.Contains(string(c.Response.Body()), "不支持查单") {
		t.Fatalf("应回 %d 并说明插件不支持查单：code=%d body=%s", code.PaymentGatewayCallFailed, src, c.Response.Body())
	}
}

// 订单已付清、被关掉的 B 收到「金额对不上」的已付回调：不入账，但要告警、发运营提醒（原来静默返回）。
func TestGatewayPaid_ClosedOnPaidOrder_AmountMismatch_NoticesOps(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rv10_a"), e.newSwPay("t_rv10_b")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "88")
	pb := e.insertPending(oid, b.name, "88")
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.paymentStatus(pb) != 3 {
		t.Fatal("前提：A 付清订单、B 被关")
	}
	if handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "87.00") || e.paymentStatus(pb) != 3 {
		t.Fatalf("金额对不上不该入账：B=%d", e.paymentStatus(pb))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("没入账的已付回调应发运营提醒")
	}
}

// 换渠道前查到旧单在网关那边已付、但当场没入成账（网关报的金额对不上）：不让换，并且发提醒（原来只打日志）。
func TestPayOrder_OldPaidButNotSettled_RefusedWithNotice(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rvp_a"), e.newSwPay("t_rvp_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setPaid(pa, "87.00")
	if _, rc := e.payWith(b.name, oid); rc != code.OrderPayFailed || b.createCount() != 0 || e.paymentStatus(pa) != 0 {
		t.Fatalf("A 已付没入成账应不让换：code=%d B 下单 %d 次 A=%d", rc, b.createCount(), e.paymentStatus(pa))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("网关说已付、没入成账，应发运营提醒")
	}
}

// 订单退一部分到余额（RefundOrderPartToBalance）：不能从标了重复收款的那张单上退（那笔要原样整笔退给客户）。
func TestRefundOrderPartToBalance_SkipsDuplicatePayment(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a, b := e.newSwPay("t_rvd_a"), e.newSwPay("t_rvd_b")
	oid := e.newOrder("88")
	pb := e.insertPending(oid, b.name, "88") // 先建（id 小），后付成重复收款
	pa := e.insertPending(oid, a.name, "88")
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") {
		t.Fatal("前提：A 付清订单")
	}
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET status = 1, paid_at = NOW(),
		extra = jsonb_build_object('duplicate_of', $2::text, 'duplicate_reason', 'order_paid') WHERE payment_no = $1`, pb, pa); err != nil {
		t.Fatal(err)
	}
	res, err := RefundOrderPartToBalance(e.ctx, oid, "50", "降配退差价", "#t_rvd")
	if err != nil || res == nil {
		t.Fatalf("退 50 到余额：%v %+v", err, res)
	}
	var n int
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM refunds WHERE payment_id = $1`, e.paymentID(pb)).Scan(&n)
	if n != 0 {
		t.Fatalf("不该从重复收款的那张单上退，退了 %d 笔", n)
	}
}

// 「已付」回包带上真正付钱的渠道：换渠道前查到 A 已付。
func TestPayOrder_PaidResponse_CarriesPayMethod(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_rvpm_a"), e.newSwPay("t_rvpm_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setPaid(pa, "88.00")
	r, rc := e.payWith(b.name, oid)
	if rc != code.OrderSuccess || r.PayStatus != "paid" || r.PayMode != plugin.PayModePaid || r.PayMethod != a.name {
		t.Fatalf("应回已付、pay_method=%s：code=%d %+v", a.name, rc, r)
	}
}
