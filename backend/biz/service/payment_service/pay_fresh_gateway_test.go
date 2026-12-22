package payment_service

// 支付宝当面付这类「同一单号只能申请一次码」的产品（Fresh）：
//   - 码记进这笔支付单的 payments.extra，支付单还待支付、码还没过期时同一订单再点，直接回同一张码，
//     不新建、不关旧码——客户拿着哪张码付都是同一张单（cr-1210 pay-02）；
//   - 过期或已关才新建；新建、关旧之前先问网关旧码是不是已经付了，付了就当场入账。
// 要测试库。

import (
	"context"
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

// freshPay 像支付宝当面付的测试渠道：场景 alipay 出 Fresh 的 precreate 码，场景 pc 出 Native（换产品用）；
// 查单按 paid 回答，没扫过的码查单报「交易不存在」（支付宝对还没人扫的当面付单回 ACQ.TRADE_NOT_EXIST，
// 真插件把它包成 plugin.ErrTradeNotExist = 没付，2.6.3.1 A1）。
type freshPay struct {
	planPay
	paid    map[string]string // 商户单号 → 付了多少
	queried []string
}

func (p *freshPay) Query(_ context.Context, no string) (*plugin.PaymentQueryResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queried = append(p.queried, no)
	if amt, ok := p.paid[no]; ok {
		return &plugin.PaymentQueryResult{Paid: true, GatewayTradeNo: "2026121122001" + no, TotalAmount: amt}, nil
	}
	return nil, fmt.Errorf("%w: alipay trade query failed: ACQ.TRADE_NOT_EXIST 交易不存在", plugin.ErrTradeNotExist)
}

func (p *freshPay) precreates() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, r := range p.creates {
		if r.Plan != nil && r.Plan.Product == "precreate" {
			n++
		}
	}
	return n
}

func (p *freshPay) queriedNos() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.queried...)
}

func newFreshPay(t *testing.T, e *gwEnv, name string) *freshPay {
	t.Helper()
	fake := &freshPay{planPay: planPay{name: name, failOnce: map[string]bool{}}, paid: map[string]string{}}
	if !plugin.Replace(fake) {
		t.Fatal("register fake plugin failed")
	}
	t.Cleanup(func() { plugin.Unregister(fake.name) })
	if err := e.pm.SetEnabled(e.ctx, fake.name, true); err != nil {
		t.Fatal(err)
	}
	return fake
}

func (e *gwEnv) payScene(method string, oid int64, scene string) *order.PayOrderResp {
	e.t.Helper()
	r, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: method, Scene: strp(scene)})
	if rc != code.OrderSuccess {
		e.t.Fatalf("付款失败 code=%d", rc)
	}
	return r
}

// expireFreshCode 让这张码到期（等于时间过了码的有效期）。
func (e *gwEnv) expireFreshCode(no string) {
	e.t.Helper()
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET extra = jsonb_set(extra, '{pay_qr_expires_at}', to_jsonb(NOW() - interval '1 minute'))
		WHERE payment_no = $1 AND extra ? 'pay_qr_expires_at'`, no); err != nil {
		e.t.Fatal(err)
	}
}

// 客户拿到第一张码（截了图 / 点了「打开支付宝付款」），又点了一次「去支付」：回的还是同一张码，不再申请新码、不关旧码；
// 客户拿着哪张去付都是同一张单，回调照常入账。
func TestPayOrder_FreshCode_SameCodeWhileValid_PayingFirstCredits(t *testing.T) {
	e := newGwEnv(t)
	fake := newFreshPay(t, e, "t_fresh_same")
	oid := e.newOrder("88")
	r1 := e.payScene(fake.name, oid, "alipay")
	if r1.PayMode != plugin.PayModeQRCode || r1.PaymentNo == "" || r1.QrContent == "" {
		t.Fatalf("第一次应出当面付码：%+v", r1)
	}
	r2 := e.payScene(fake.name, oid, "alipay")
	if r2.PaymentNo != r1.PaymentNo || r2.QrContent != r1.QrContent || r2.PayUrl != r1.PayUrl ||
		r2.PayMode != plugin.PayModeQRCode || r2.PayStatus != "pending" || r2.PayProduct != "precreate" {
		t.Fatalf("码还有效，再点应回同一张：\n第一次 %+v\n第二次 %+v", r1, r2)
	}
	if n := fake.precreates(); n != 1 {
		t.Fatalf("不该再向网关申请新码，申请了 %d 次", n)
	}
	if n := e.countOrderPayments(oid); n != 1 || e.paymentStatus(r1.PaymentNo) != 0 {
		t.Fatalf("应只有一张待支付单：%d 张，状态 %d", n, e.paymentStatus(r1.PaymentNo))
	}
	// 客户拿第二次看到的码（就是第一张）付了
	if !handleGatewayPaid(e.ctx, fake.name, r1.PaymentNo, "2026121122001"+r1.PaymentNo, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatalf("付了这张码，回调应入账：order.status=%d", e.orderStatus(oid))
	}
}

// 码过期了（码的有效期到了，网关那边也关了）：再点新建一张码，旧单关掉；关之前先查过旧单。
func TestPayOrder_FreshCode_ExpiredIssuesNewCode(t *testing.T) {
	e := newGwEnv(t)
	fake := newFreshPay(t, e, "t_fresh_expired")
	oid := e.newOrder("88")
	r1 := e.payScene(fake.name, oid, "alipay")
	e.expireFreshCode(r1.PaymentNo)

	r2 := e.payScene(fake.name, oid, "alipay")
	if r2.PaymentNo == r1.PaymentNo || r2.PayMode != plugin.PayModeQRCode || fake.precreates() != 2 {
		t.Fatalf("旧码过期应新建：%s → %+v（申请码 %d 次）", r1.PaymentNo, r2, fake.precreates())
	}
	if e.paymentStatus(r1.PaymentNo) != 3 || e.paymentStatus(r2.PaymentNo) != 0 {
		t.Fatalf("旧单关、新单待支付：%d %d", e.paymentStatus(r1.PaymentNo), e.paymentStatus(r2.PaymentNo))
	}
	if q := fake.queriedNos(); len(q) != 1 || q[0] != r1.PaymentNo {
		t.Fatalf("关旧单之前应先查它：%v", q)
	}
	// 新码在有效期内再点：回新码
	if r3 := e.payScene(fake.name, oid, "alipay"); r3.PaymentNo != r2.PaymentNo || fake.precreates() != 2 {
		t.Fatalf("新码有效期内再点应回新码：%s / %s", r2.PaymentNo, r3.PaymentNo)
	}
}

// 码过期前客户付了、回调一直没到，过期后又点：查单已付 → 当场入账，不再发新码、不关它。
func TestPayOrder_FreshCode_ExpiredButPaid_SettlesInsteadOfNewCode(t *testing.T) {
	e := newGwEnv(t)
	fake := newFreshPay(t, e, "t_fresh_paid")
	oid := e.newOrder("88")
	r1 := e.payScene(fake.name, oid, "alipay")
	fake.mu.Lock()
	fake.paid[r1.PaymentNo] = "88.00"
	fake.mu.Unlock()
	e.expireFreshCode(r1.PaymentNo)

	r2, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: fake.name, Scene: strp("alipay")})
	if rc != code.OrderSuccess || r2.PayStatus != "paid" || r2.PayMode != plugin.PayModePaid || r2.PaymentNo != r1.PaymentNo {
		t.Fatalf("旧码已付，应当场入账并回已付清：code=%d %+v", rc, r2)
	}
	if fake.precreates() != 1 || e.countOrderPayments(oid) != 1 {
		t.Fatalf("不该再发新码：申请码 %d 次，支付单 %d 张", fake.precreates(), e.countOrderPayments(oid))
	}
	if e.paymentStatus(r1.PaymentNo) != 1 || e.orderStatus(oid) != 1 {
		t.Fatalf("旧码应入账、订单付清：payment=%d order=%d", e.paymentStatus(r1.PaymentNo), e.orderStatus(oid))
	}
}

// 支付单已关（客户中途换了别的付法，旧码被关掉）：再回来点当面付，新建一张码，不回那张已关的。
func TestPayOrder_FreshCode_ClosedIssuesNewCode(t *testing.T) {
	e := newGwEnv(t)
	fake := newFreshPay(t, e, "t_fresh_closed")
	oid := e.newOrder("88")
	r1 := e.payScene(fake.name, oid, "alipay")
	rNative := e.payScene(fake.name, oid, "pc") // 换成电脑扫码（另一种产品）：新建，当面付那张被关
	if rNative.PaymentNo == r1.PaymentNo || e.paymentStatus(r1.PaymentNo) != 3 {
		t.Fatalf("前提：换产品应新建并关掉当面付那张：%s / %s status=%d", r1.PaymentNo, rNative.PaymentNo, e.paymentStatus(r1.PaymentNo))
	}
	r2 := e.payScene(fake.name, oid, "alipay")
	if r2.PaymentNo == r1.PaymentNo || r2.PaymentNo == rNative.PaymentNo || fake.precreates() != 2 {
		t.Fatalf("已关的码不该再回，应新建：%s / %s / %s", r1.PaymentNo, rNative.PaymentNo, r2.PaymentNo)
	}
	if e.paymentStatus(r2.PaymentNo) != 0 || e.paymentStatus(rNative.PaymentNo) != 3 {
		t.Fatalf("新码待支付、扫码那张关掉：%d %d", e.paymentStatus(r2.PaymentNo), e.paymentStatus(rNative.PaymentNo))
	}
}
