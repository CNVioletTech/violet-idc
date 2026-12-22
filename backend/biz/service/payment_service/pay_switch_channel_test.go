package payment_service

// 2.6.3.1 路 1 付款：换渠道 / 改用余额付时别把客户已经付了的旧单关掉（A1），PayOrder 建单前锁订单复查、
// 同一订单第二笔入账发「重复收款」提醒（A2），补单接口「网关也没付」回 60812（A3）。
// 两个假渠道都是进程内的假插件（不连外网）。要测试库。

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

	"github.com/cloudwego/hertz/pkg/app"
)

// swPay 假的在线渠道：下单给跳转地址；查单按 paid 回答（没付回「没付」），queryErr 非空时查单报错；
// createErr 非空时下单失败。onPlan / onCreate 在出计划 / 下单时跑一次，模拟回调恰好落在 PayOrder 中间。
type swPay struct {
	name string

	mu        sync.Mutex
	paid      map[string]string // 商户单号 → 网关实收
	queryErr  error
	createErr error
	creates   []string
	queries   []string
	onPlan    func()
	onCreate  func()
}

func (p *swPay) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypePayment, Title: "test switch"}
}
func (p *swPay) ExternalPlugin() bool { return true }
func (p *swPay) PlanPayment(context.Context, plugin.PaymentRequest) (*plugin.PaymentPlan, error) {
	p.mu.Lock()
	f := p.onPlan
	p.onPlan = nil
	p.mu.Unlock()
	if f != nil {
		f()
	}
	return nil, nil
}
func (p *swPay) CreatePayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	p.mu.Lock()
	p.creates = append(p.creates, req.OutTradeNo)
	f, err := p.onCreate, p.createErr
	p.onCreate = nil
	p.mu.Unlock()
	if f != nil {
		f()
	}
	if err != nil {
		return nil, err
	}
	return &plugin.PaymentResult{PayURL: "https://pay.example.com/submit?out_trade_no=" + req.OutTradeNo}, nil
}
func (p *swPay) VerifyCallback(context.Context, plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("unused")
}
func (p *swPay) Refund(context.Context, plugin.RefundRequest) (string, error) {
	return "", errors.New("unused")
}
func (p *swPay) Query(_ context.Context, no string) (*plugin.PaymentQueryResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queries = append(p.queries, no)
	if p.queryErr != nil {
		return nil, p.queryErr
	}
	if amt, ok := p.paid[no]; ok {
		return &plugin.PaymentQueryResult{Paid: true, GatewayTradeNo: "T" + no, TotalAmount: amt}, nil
	}
	return &plugin.PaymentQueryResult{Paid: false}, nil
}

func (p *swPay) setPaid(no, amount string) {
	p.mu.Lock()
	p.paid[no] = amount
	p.mu.Unlock()
}
func (p *swPay) setQueryErr(err error) {
	p.mu.Lock()
	p.queryErr = err
	p.mu.Unlock()
}
func (p *swPay) setCreateErr(err error) {
	p.mu.Lock()
	p.createErr = err
	p.mu.Unlock()
}
func (p *swPay) createCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.creates)
}

func (e *gwEnv) newSwPay(name string) *swPay {
	e.t.Helper()
	fake := &swPay{name: name, paid: map[string]string{}}
	if !plugin.Replace(fake) {
		e.t.Fatal("register fake plugin failed")
	}
	e.t.Cleanup(func() { plugin.Unregister(fake.name) })
	if err := e.pm.SetEnabled(e.ctx, fake.name, true); err != nil {
		e.t.Fatal(err)
	}
	return fake
}

func (e *gwEnv) payWith(method string, oid int64) (*order.PayOrderResp, int) {
	return order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: method})
}

// mustPend 客户点「去支付」拿到一张待支付单。
func (e *gwEnv) mustPend(method string, oid int64) string {
	e.t.Helper()
	r, rc := e.payWith(method, oid)
	if rc != code.OrderSuccess || r.PaymentNo == "" || r.PayStatus != "pending" {
		e.t.Fatalf("用 %s 付款应拿到待支付单：code=%d %+v", method, rc, r)
	}
	return r.PaymentNo
}

func (e *gwEnv) seedCash(balance string) {
	e.t.Helper()
	if _, err := globals.DB.Pool.Exec(e.ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, status, priority, created_at, updated_at)
		VALUES ($1, 'cash', 'CNY', '现金', $2::numeric, 1, 1, NOW(), NOW())`, e.tenantID, balance); err != nil {
		e.t.Fatalf("seed account: %v", err)
	}
}

func (e *gwEnv) orderNo(oid int64) string {
	e.t.Helper()
	var no string
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT order_no FROM orders WHERE id = $1`, oid).Scan(&no); err != nil {
		e.t.Fatal(err)
	}
	return no
}

func (e *gwEnv) orderPaidAmount(oid int64) string {
	var s string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(paid_amount, 0)::numeric(20,2)::text FROM orders WHERE id = $1`, oid).Scan(&s)
	return s
}

func (e *gwEnv) paymentID(no string) int64 {
	e.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT id FROM payments WHERE payment_no = $1`, no).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// duplicateOf 支付单上记的「重复收款」标记（extra.duplicate_of），没有回空串。
func (e *gwEnv) duplicateOf(no string) string {
	var s string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(extra->>'duplicate_of', '') FROM payments WHERE payment_no = $1`, no).Scan(&s)
	return s
}

func (e *gwEnv) pendingCount(oid int64) int {
	var n int
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM payments WHERE related_type = 'order' AND related_id = $1 AND status = 0`, oid).Scan(&n)
	return n
}

// insertPending 直接种一张这个渠道的待支付单（模拟两张单同时开着）。
func (e *gwEnv) insertPending(oid int64, method, amount string) string {
	e.t.Helper()
	no := fmt.Sprintf("PAYT%d", time.Now().UnixNano())
	if _, err := globals.DB.Pool.Exec(e.ctx, `INSERT INTO payments (payment_no, tenant_id, type, amount, currency, foreign_amount, payment_method, payment_gateway, related_type, related_id, status, created_at, updated_at)
		VALUES ($1, $2, 'pay', $3::numeric, 'CNY', $3::numeric, $4, $4, 'order', $5, 0, NOW(), NOW())`, no, e.tenantID, amount, method, oid); err != nil {
		e.t.Fatal(err)
	}
	return no
}

// waitOpsNotice 等「重复收款」运营提醒落进通知记录（后台发，最多等 5 秒）。没等到返回 false。
func (e *gwEnv) waitOpsNotice(orderNo string) bool {
	e.t.Helper()
	e.t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM notification_logs WHERE event = 'pay.duplicate' AND content LIKE '%' || $1 || '%'`, orderNo)
	})
	for i := 0; i < 50; i++ {
		var n int
		_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM notification_logs WHERE event = 'pay.duplicate' AND tenant_id = 0 AND content LIKE '%' || $1 || '%'`, orderNo).Scan(&n)
		if n > 0 {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// ---------------- A1 换渠道 ----------------

// 客户在 A 上付了钱，回调还没到，又换 B 点「去支付」：先查到 A 已付，当场入账，不向 B 下单、不关 A。
func TestPayOrder_SwitchChannel_OldPaidAtGateway_SettlesInsteadOfClosing(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw1_a"), e.newSwPay("t_sw1_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setPaid(pa, "88.00")

	r, rc := e.payWith(b.name, oid)
	if rc != code.OrderSuccess || r.PayStatus != "paid" || r.PayMode != plugin.PayModePaid || r.PaymentNo != pa {
		t.Fatalf("A 已付，换 B 应当场入账、回已付清：code=%d %+v", rc, r)
	}
	if n := b.createCount(); n != 0 {
		t.Fatalf("A 已付，不该再向 B 下单（客户会再付一次），下了 %d 次", n)
	}
	if n := e.countOrderPayments(oid); n != 1 {
		t.Fatalf("不该再建新的支付单，现在有 %d 张", n)
	}
	if e.paymentStatus(pa) != 1 || e.orderStatus(oid) != 1 {
		t.Fatalf("A 应入账、订单付清：payment=%d order=%d", e.paymentStatus(pa), e.orderStatus(oid))
	}
}

// A 查单报错（网络 / 网关出错）：不让换，回新码；A 原样留着，继续用 A 付照常。
func TestPayOrder_SwitchChannel_OldQueryFails_Refused(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw2_a"), e.newSwPay("t_sw2_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setQueryErr(errors.New("dial tcp 198.51.100.1:443: i/o timeout"))

	c := e.reqCtx("")
	_, rc := order_service.Get().PayOrder(e.ctx, c, &order.PayOrderReq{Id: oid, PayMethod: b.name})
	if rc != code.OrderPrevPaymentPending {
		t.Fatalf("A 查不清，换 B 应回 %d（上一笔付款还在确认中），得到 %d", code.OrderPrevPaymentPending, rc)
	}
	// 付款页要知道是哪个渠道那笔还在确认，好提示「继续用原来的方式」、帮客户选回去
	if body := string(c.Response.Body()); !strings.Contains(body, `"prev_pay_method":"`+a.name+`"`) || !strings.Contains(body, `"prev_payment_no":"`+pa+`"`) {
		t.Fatalf("60712 应带上原来那笔的渠道和单号：%s", body)
	}
	if e.paymentStatus(pa) != 0 || b.createCount() != 0 || e.countOrderPayments(oid) != 1 {
		t.Fatalf("不让换时 A 应原样待支付、不向 B 下单：A=%d B 下单 %d 次，支付单 %d 张",
			e.paymentStatus(pa), b.createCount(), e.countOrderPayments(oid))
	}
	if again := e.mustPend(a.name, oid); again != pa {
		t.Fatalf("继续用 A 付应复用原来那张：%s / %s", pa, again)
	}
}

// A 的插件被管理员停了：2.6.3.1 复核 P1-5 起算「永远查不清」、放行并提醒，见 pay_review_regression_test.go
// TestPayOrder_OldPluginOff_SwitchesWithOpsNotice（原来这里断言不让换）。

// 网关明说没有这笔交易（支付宝 ACQ.TRADE_NOT_EXIST）= 没付：照常换，B 下单成功以后关 A。
func TestPayOrder_SwitchChannel_OldTradeNotExist_Switches(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw4_a"), e.newSwPay("t_sw4_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	a.setQueryErr(fmt.Errorf("%w：alipay trade query failed: ACQ.TRADE_NOT_EXIST 交易不存在", plugin.ErrTradeNotExist))

	pb := e.mustPend(b.name, oid)
	if e.paymentStatus(pa) != 3 || e.paymentStatus(pb) != 0 {
		t.Fatalf("A 没付，换 B 后 A 应关、B 待支付：A=%d B=%d", e.paymentStatus(pa), e.paymentStatus(pb))
	}
}

// 旧单最后一次发码超过放行窗口、查不清也放行：窗口改成按发码时间算 30 分钟（复核 P1-5 / RV8），见
// pay_review_regression_test.go TestPayOrder_UnclearAfterWindow_Switches、TestPayOrder_ReissuedOldPayment_UnclearWindowFromIssue。

// B 下单失败：A 原样留着（客户和回调都还能用 A），B 这张没下成的单不留着挂起。
func TestPayOrder_SwitchChannel_NewChannelFails_OldKept(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw6_a"), e.newSwPay("t_sw6_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	b.setCreateErr(errors.New("网关报错：系统繁忙"))

	if _, rc := e.payWith(b.name, oid); rc != code.OrderPayFailed {
		t.Fatalf("B 下单失败应报支付失败，得到 %d", rc)
	}
	if st := e.paymentStatus(pa); st != 0 {
		t.Fatalf("B 没下成，A 不该被关，得到 status=%d", st)
	}
	if n := e.pendingCount(oid); n != 1 {
		t.Fatalf("应只剩 A 一张待支付（B 没下成的那张不挂着），现在 %d 张", n)
	}
	// A 的回调到了照常入账
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatalf("A 的回调应照常入账：order=%d", e.orderStatus(oid))
	}
}

// 组合支付（余额 + B）B 下单失败：本次抵扣的余额退回，A（整单金额的老单）原样留着。
func TestPayOrder_SwitchChannel_CombinedNewFails_OldKept(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw7_a"), e.newSwPay("t_sw7_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.seedCash("30")
	b.setCreateErr(errors.New("网关报错：系统繁忙"))

	if _, rc := e.payWith("balance+"+b.name, oid); rc != code.OrderPayFailed {
		t.Fatalf("B 下单失败应报支付失败，得到 %d", rc)
	}
	if e.cashBalance() != "30.00" || e.orderPaidAmount(oid) != "0.00" {
		t.Fatalf("本次抵扣的余额应退回：余额 %s 订单已付 %s", e.cashBalance(), e.orderPaidAmount(oid))
	}
	if st := e.paymentStatus(pa); st != 0 {
		t.Fatalf("A 的金额没变（整单），不该被关，得到 status=%d", st)
	}
}

// 换渠道时被自动关掉的 A，回调晚到、订单还没付清：照常入账，B 关掉。
func TestGatewayPaid_AutoClosedOrderStillPending_Settles(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw8_a"), e.newSwPay("t_sw8_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	pb := e.mustPend(b.name, oid) // 查 A 那一刻还没付 → 换成 B、关 A
	if e.paymentStatus(pa) != 3 {
		t.Fatalf("前提：换 B 后 A 应已关，得到 %d", e.paymentStatus(pa))
	}
	// 客户其实在 A 上付了（查单之后才付成），A 的回调这才到
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") {
		t.Fatal("订单还待支付，A 的回调应照常入账")
	}
	if e.paymentStatus(pa) != 1 || e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" {
		t.Fatalf("A 入账、订单付清：A=%d order=%d paid=%s", e.paymentStatus(pa), e.orderStatus(oid), e.orderPaidAmount(oid))
	}
	if st := e.paymentStatus(pb); st != 3 {
		t.Fatalf("订单付清后 B 应关掉，得到 %d", st)
	}
}

// 被自动关掉的 A，订单已经被 B 付清了，A 的钱又到了：不静默丢掉，记成「重复收款」（不入订单）并发运营提醒。
func TestGatewayPaid_AutoClosedOrderAlreadyPaid_RecordedAsDuplicate(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw9_a"), e.newSwPay("t_sw9_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	pb := e.mustPend(b.name, oid)
	if !handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatal("前提：B 付清订单")
	}
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") {
		t.Fatal("A 的钱已经收到：应记下来（应答成功，网关别再重推），不能只拒绝")
	}
	if e.paymentStatus(pa) != 1 || !strings.Contains(e.duplicateOf(pa), pb) {
		t.Fatalf("A 应记成收到、标重复收款（duplicate_of 含 %s）：status=%d duplicate_of=%q", pb, e.paymentStatus(pa), e.duplicateOf(pa))
	}
	if e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" {
		t.Fatalf("重复的这笔不入订单：order=%d paid=%s", e.orderStatus(oid), e.orderPaidAmount(oid))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("应发「重复收款」运营提醒（通知记录里有 pay.duplicate）")
	}
}

// 支付单还待支付、订单却已经被取消了，客户这时付了：钱记成收到、订单不复活（原样），
// 但原来只打日志——现在要给管理员发运营提醒，好去退款。
func TestGatewayPaid_OrderCancelled_PaidAnyway_NoticesOps(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_sw24_a")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "88")
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE orders SET status = 2 WHERE id = $1`, oid); err != nil {
		t.Fatal(err)
	}
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") {
		t.Fatal("钱收到了，应记下来")
	}
	if e.orderStatus(oid) != 2 || e.paymentStatus(pa) != 1 || e.duplicateReason(pa) != order_service.DupReasonOrderClosed {
		t.Fatalf("已取消的订单不该被改成已支付，这笔记成没算进订单：order=%d A=%d reason=%q", e.orderStatus(oid), e.paymentStatus(pa), e.duplicateReason(pa))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("钱收了、订单没付清，应发运营提醒")
	}
}

// 客户先选了对公转账（线下单不查网关，换渠道时直接关），又去点了 B；其实已经转了账。
// 财务看到到账去「确认收款」：订单还待支付，要能入账（原来已关闭的单一律回状态异常）。
func TestConfirmReceived_AutoClosedOfflinePayment_Settles(t *testing.T) {
	e := newGwEnv(t)
	b := e.newSwPay("t_sw22_b")
	oid := e.newOrder("88")
	po := e.insertPending(oid, "offline", "88")
	e.mustPend(b.name, oid)
	if e.paymentStatus(po) != 3 {
		t.Fatalf("前提：换 B 后对公转账单应已关，得到 %d", e.paymentStatus(po))
	}
	if rc := ConfirmPaymentReceived(e.ctx, e.paymentID(po), 0, "", "财务核对到账"); rc != code.PaymentModSuccess {
		t.Fatalf("换渠道时被自动关掉的对公转账单应能确认收款，得到 %d", rc)
	}
	if e.paymentStatus(po) != 1 || e.orderStatus(oid) != 1 {
		t.Fatalf("应入账、订单付清：po=%d order=%d", e.paymentStatus(po), e.orderStatus(oid))
	}
}

// 不是换渠道时自动关掉的已关闭单（比如组合支付回退后金额对不上的）收到了钱：钱是真收到了，记成收到、
// 不算进订单（标 duplicate_of，原因金额对不上），可以在系统里退款；同时给管理员发运营提醒。
// （2.6.3.1 复核 P0-1 起：原来拒收、网关一直重推，钱只能线下退。）
func TestGatewayPaid_ClosedStaleAmount_RecordedUnappliedWithNotice(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_sw23_a")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "58")
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET status = 3, remark = '[组合支付回退，金额已变，自动关闭]' WHERE payment_no = $1`, pa); err != nil {
		t.Fatal(err)
	}
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "58.00") {
		t.Fatal("钱收到了，应记下来")
	}
	if e.paymentStatus(pa) != 1 || e.orderStatus(oid) != 0 || e.duplicateReason(pa) != order_service.DupReasonAmountMismatch {
		t.Fatalf("记成收到、不算进订单：A=%d order=%d reason=%q", e.paymentStatus(pa), e.orderStatus(oid), e.duplicateReason(pa))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("应发运营提醒")
	}
}

// 补单接口对换渠道时被自动关掉、网关说已付的单也能入账（原来回 60806）。
func TestAdminSyncPayment_AutoClosedOrderPayment_Settles(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw10_a"), e.newSwPay("t_sw10_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	e.mustPend(b.name, oid)
	a.setPaid(pa, "88.00")

	_, rc := Get().AdminSyncPayment(e.ctx, app.NewContext(1), &payment.AdminSyncPaymentReq{Id: e.paymentID(pa)})
	if rc != code.PaymentModSuccess || e.paymentStatus(pa) != 1 || e.orderStatus(oid) != 1 {
		t.Fatalf("补单应入账：code=%d A=%d order=%d", rc, e.paymentStatus(pa), e.orderStatus(oid))
	}
}

// ---------------- A1 余额付那条路 ----------------

// A 已付、回调没到，客户改用余额付：先查到 A 已付，当场入账，不扣余额。
func TestPayOrder_BalanceAfterGateway_OldPaid_SettlesNoCharge(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_sw11_a")
	oid := e.newOrder("88")
	e.seedCash("200")
	pa := e.mustPend(a.name, oid)
	a.setPaid(pa, "88.00")

	r, rc := e.payWith("balance", oid)
	if rc != code.OrderSuccess || r.PayStatus != "paid" || r.PaymentNo != pa {
		t.Fatalf("A 已付，改用余额付应当场入账 A、回已付清：code=%d %+v", rc, r)
	}
	if e.cashBalance() != "200.00" || e.paymentStatus(pa) != 1 || e.orderStatus(oid) != 1 {
		t.Fatalf("不该扣余额：余额 %s A=%d order=%d", e.cashBalance(), e.paymentStatus(pa), e.orderStatus(oid))
	}
}

// A 查不清，改用余额付：不让付（不扣余额、不关 A），回新码。
func TestPayOrder_BalanceAfterGateway_OldQueryFails_Refused(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_sw12_a")
	oid := e.newOrder("88")
	e.seedCash("200")
	pa := e.mustPend(a.name, oid)
	a.setQueryErr(errors.New("dial tcp: i/o timeout"))

	if _, rc := e.payWith("balance", oid); rc != code.OrderPrevPaymentPending {
		t.Fatalf("A 查不清，余额付应回 %d，得到 %d", code.OrderPrevPaymentPending, rc)
	}
	if e.cashBalance() != "200.00" || e.paymentStatus(pa) != 0 || e.orderStatus(oid) != 0 {
		t.Fatalf("不该扣余额、不该关 A：余额 %s A=%d order=%d", e.cashBalance(), e.paymentStatus(pa), e.orderStatus(oid))
	}
}

// A 没付，改用余额付：照常扣余额付清，A 关掉。
func TestPayOrder_BalanceAfterGateway_OldUnpaid_PaysAndClosesOld(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_sw13_a")
	oid := e.newOrder("88")
	e.seedCash("200")
	pa := e.mustPend(a.name, oid)

	if r, rc := e.payWith("balance", oid); rc != code.OrderSuccess || r.PayStatus != "paid" {
		t.Fatalf("余额付应成功：code=%d %+v", rc, r)
	}
	if e.cashBalance() != "112.00" || e.paymentStatus(pa) != 3 || e.orderStatus(oid) != 1 {
		t.Fatalf("扣 88、关 A、订单付清：余额 %s A=%d order=%d", e.cashBalance(), e.paymentStatus(pa), e.orderStatus(oid))
	}
}

// 管理员后台余额扣款同一个检查：A 查不清不扣，A 已付就当场入账、不扣余额。
func TestAdminPayOrderByBalance_ChecksOtherChannelFirst(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_sw14_a")
	oid := e.newOrder("88")
	e.seedCash("200")
	pa := e.mustPend(a.name, oid)
	a.setQueryErr(errors.New("dial tcp: i/o timeout"))
	req := &order.AdminPayOrderByBalanceReq{Id: oid}
	if _, rc := order_service.Get().AdminPayOrderByBalance(e.ctx, app.NewContext(1), req); rc != code.OrderPrevPaymentPending {
		t.Fatalf("A 查不清，后台扣款应回 %d，得到 %d", code.OrderPrevPaymentPending, rc)
	}
	if e.cashBalance() != "200.00" || e.paymentStatus(pa) != 0 {
		t.Fatalf("不该扣余额、不该关 A：余额 %s A=%d", e.cashBalance(), e.paymentStatus(pa))
	}
	a.setQueryErr(nil)
	a.setPaid(pa, "88.00")
	if _, rc := order_service.Get().AdminPayOrderByBalance(e.ctx, app.NewContext(1), req); rc != code.OrderAlreadyPaid {
		t.Fatalf("A 已付，后台扣款应回订单已支付，得到 %d", rc)
	}
	if e.cashBalance() != "200.00" || e.paymentStatus(pa) != 1 || e.orderStatus(oid) != 1 {
		t.Fatalf("A 应入账、不扣余额：余额 %s A=%d order=%d", e.cashBalance(), e.paymentStatus(pa), e.orderStatus(oid))
	}
}

// ---------------- A2 PayOrder 中间订单被付清 ----------------

// 回调落在出计划那一刻（建单之前）：锁订单复查发现已付清，不建单、不向网关下单。
func TestPayOrder_PaidDuringPlan_NoNewPayment(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw15_a"), e.newSwPay("t_sw15_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	b.mu.Lock()
	b.onPlan = func() { handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") }
	b.mu.Unlock()

	r, rc := e.payWith(b.name, oid)
	if rc != code.OrderAlreadyPaid {
		t.Fatalf("订单已被 A 付清，应回订单已支付，得到 code=%d %+v", rc, r)
	}
	if b.createCount() != 0 || e.pendingCount(oid) != 0 {
		t.Fatalf("不该向 B 下单、不该留待支付单：B 下单 %d 次，待支付 %d 张", b.createCount(), e.pendingCount(oid))
	}
}

// 回调落在向 B 下单的那一刻：B 的码不交给客户，B 关掉，回已付并带上真正付钱的渠道（复核第 6 条：原来回 110007）。
func TestPayOrder_PaidDuringCreate_CodeWithheld(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw16_a"), e.newSwPay("t_sw16_b")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	b.mu.Lock()
	b.onCreate = func() { handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") }
	b.mu.Unlock()

	r, rc := e.payWith(b.name, oid)
	if rc != code.OrderSuccess || r.PayStatus != "paid" || r.PayUrl != "" || r.PayMethod != a.name || r.PaymentNo != pa {
		t.Fatalf("下单期间订单被 A 付清，B 的码不该交给客户、回已付 pay_method=%s：code=%d %+v", a.name, rc, r)
	}
	if e.paymentStatus(pa) != 1 || e.orderStatus(oid) != 1 || e.pendingCount(oid) != 0 {
		t.Fatalf("A 入账、订单付清、B 不留着：A=%d order=%d 待支付 %d 张", e.paymentStatus(pa), e.orderStatus(oid), e.pendingCount(oid))
	}
}

// 同一订单两张单都开着、先后都付了：第二笔记成收到、标重复收款、发运营提醒（原来静默入账）。
func TestGatewayPaid_SecondPaymentOnPaidOrder_FlagsDuplicate(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw17_a"), e.newSwPay("t_sw17_b")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "88")
	pb := e.insertPending(oid, b.name, "88")
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatal("前提：A 付清订单")
	}
	if !handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "88.00") {
		t.Fatal("B 的钱收到了，应记下来")
	}
	if e.paymentStatus(pb) != 1 || !strings.Contains(e.duplicateOf(pb), pa) || e.orderPaidAmount(oid) != "88.00" {
		t.Fatalf("B 应标重复收款、不入订单：B=%d duplicate_of=%q paid=%s", e.paymentStatus(pb), e.duplicateOf(pb), e.orderPaidAmount(oid))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("应发「重复收款」运营提醒")
	}
}

// 订单已经付清以后又冒出一张还待支付的单（并发建出来的 / 别处没关掉的），客户也付了：同样标重复收款、发提醒。
func TestGatewayPaid_PendingPaymentOnPaidOrder_FlagsDuplicate(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw20_a"), e.newSwPay("t_sw20_b")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "88")
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatal("前提：A 付清订单")
	}
	pb := e.insertPending(oid, b.name, "88")
	if !handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "88.00") || e.paymentStatus(pb) != 1 {
		t.Fatal("B 的钱收到了，应记下来")
	}
	if !strings.Contains(e.duplicateOf(pb), pa) || e.orderPaidAmount(oid) != "88.00" {
		t.Fatalf("B 应标重复收款（duplicate_of 含 %s）、不入订单：duplicate_of=%q paid=%s", pa, e.duplicateOf(pb), e.orderPaidAmount(oid))
	}
	if !e.waitOpsNotice(e.orderNo(oid)) {
		t.Fatal("应发「重复收款」运营提醒")
	}
}

// 管理员对重复收款的那张单走退款（全额）：只退这笔钱，订单不能被置成已退款、机器不能被停。
func TestRefund_DuplicatePayment_DoesNotRefundOrder(t *testing.T) {
	e := newGwEnv(t)
	a, b := e.newSwPay("t_sw18_a"), e.newSwPay("t_sw18_b")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "88")
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatal("前提：A 付清订单")
	}
	// B 是重复收的那笔：已收到、标了 duplicate_of（A2 入账时打的标记，这里直接种）
	pb := e.insertPending(oid, b.name, "88")
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET status = 1, paid_at = NOW(),
		extra = jsonb_build_object('duplicate_of', $2::text) WHERE payment_no = $1`, pb, pa); err != nil {
		t.Fatal(err)
	}
	var rid int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO refunds (tenant_id, refund_no, payment_id, amount, reason, status, completed_at, created_at, updated_at)
		VALUES ($1, $2, $3, 88, '重复收款退款', 3, NOW(), NOW(), NOW()) RETURNING id`, e.tenantID, "RFT"+pb, e.paymentID(pb)).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM refunds WHERE id = $1`, rid) })

	applyRefundSideEffects(e.ctx, rid)
	if st := e.orderStatus(oid); st != 1 {
		t.Fatalf("退的是重复收的那笔，订单应仍是已支付，得到 status=%d", st)
	}
}

// ---------------- A3 补单接口回码 ----------------

// 待支付、网关也没付（含网关说没有这笔交易）：回 60812「支付尚未完成」，不再回 60800「支付操作成功」。
func TestAdminSyncPayment_PendingNotPaid_ReturnsNotPaid(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_sw19_a")
	oid := e.newOrder("88")
	pa := e.mustPend(a.name, oid)
	_, rc := Get().AdminSyncPayment(e.ctx, app.NewContext(1), &payment.AdminSyncPaymentReq{Id: e.paymentID(pa)})
	if rc != code.PaymentNotPaid || e.paymentStatus(pa) != 0 {
		t.Fatalf("网关没付应回 %d、单子不动：code=%d status=%d", code.PaymentNotPaid, rc, e.paymentStatus(pa))
	}
	a.setQueryErr(fmt.Errorf("%w：ACQ.TRADE_NOT_EXIST", plugin.ErrTradeNotExist))
	_, rc = Get().AdminSyncPayment(e.ctx, app.NewContext(1), &payment.AdminSyncPaymentReq{Id: e.paymentID(pa)})
	if rc != code.PaymentNotPaid {
		t.Fatalf("网关说没有这笔交易也是没付，应回 %d，得到 %d", code.PaymentNotPaid, rc)
	}
}
