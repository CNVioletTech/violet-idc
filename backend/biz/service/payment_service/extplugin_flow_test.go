package payment_service

// 走真实的外部插件适配器（pkg/extplugin 的 paymentAdapter），只把 HTTP 传输换成进程内的假插件（不起服务、不连网）。
// 要测试库。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// fakeExtPay 假的外部支付插件服务：/payment/create 给跳转地址（rejectNos 里的单号回插件报错，像聚合支付对重复单号拒单）；
// /payment/query 按 paid 回答（只有清单声明了 query 才会被调）。
type fakeExtPay struct {
	mu        sync.Mutex
	rejectNos map[string]bool
	paid      map[string]bool
	creates   []map[string]any // /payment/create 收到的 args
	amounts   map[string]string
	queries   []string
}

func (f *fakeExtPay) CallInto(_ context.Context, path string, body any, out any) error {
	raw, _ := sonic.Marshal(body)
	var env struct {
		Args map[string]any `json:"args"`
	}
	_ = sonic.Unmarshal(raw, &env)
	no, _ := env.Args["out_trade_no"].(string)
	f.mu.Lock()
	defer f.mu.Unlock()
	var resp map[string]any
	switch path {
	case "/payment/create":
		f.creates = append(f.creates, env.Args)
		if amt, _ := env.Args["amount"].(string); amt != "" {
			f.amounts[no] = amt
		}
		if f.rejectNos[no] {
			return errors.New("插件 /payment/create 失败：商户订单号重复")
		}
		resp = map[string]any{"pay_url": "https://pay.example.com/submit?out_trade_no=" + no}
	case "/payment/query":
		f.queries = append(f.queries, no)
		resp = map[string]any{"paid": f.paid[no], "gateway_trade_no": "EXT" + no, "total_amount": f.amounts[no]}
	default:
		return errors.New("假插件没实现 " + path)
	}
	b, _ := sonic.Marshal(resp)
	return sonic.Unmarshal(b, out)
}

// useExtPay 注册并启用一个外部支付插件（清单按 caps 声明可选动词）。
func (e *gwEnv) useExtPay(name string, caps []string) *fakeExtPay {
	e.t.Helper()
	f := &fakeExtPay{rejectNos: map[string]bool{}, paid: map[string]bool{}, amounts: map[string]string{}}
	mf := &extplugin.Manifest{Contract: extplugin.ContractVersion, Name: name, Type: plugin.TypePayment, Title: "测试外部支付",
		Version: "1.0.0", Capabilities: caps}
	p, err := extplugin.NewWithTransport(mf, f, func(string) map[string]string { return map[string]string{} })
	if err != nil {
		e.t.Fatal(err)
	}
	if !plugin.Replace(p) {
		e.t.Fatal("register external plugin failed")
	}
	e.t.Cleanup(func() { plugin.Unregister(name) })
	if err := e.pm.SetEnabled(e.ctx, name, true); err != nil {
		e.t.Fatal(err)
	}
	return f
}

// 外部插件没声明查单（capabilities 没有 query）：查单回的「没付」只是「不知道」。复用的单在插件那边下单失败时
// 照 2.5.0.3 报错，不换新单、不关旧单——客户可能已经付了、回调还没到（cr-1210 pay-01，复核-pay 问题 1）。
func TestPayOrder_ExternalPluginWithoutQuery_ReuseFailureKeepsOriginal(t *testing.T) {
	e := newGwEnv(t)
	e.useSiteDomain(gwHost)
	f := e.useExtPay("t_ext_noquery", nil)
	oid := e.newOrder("88")
	pay := func() (*order.PayOrderResp, int) {
		return order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: "t_ext_noquery"})
	}
	r1, rc := pay()
	if rc != code.OrderSuccess || r1.PaymentNo == "" {
		t.Fatalf("第一次付款：code=%d %+v", rc, r1)
	}
	f.mu.Lock()
	f.rejectNos[r1.PaymentNo] = true // 客户付了，插件那边对同一单号再下单报重复
	f.mu.Unlock()

	r2, rc := pay()
	if rc != code.OrderPayFailed {
		t.Fatalf("查不了单时应照 2.5.0.3 报错，得到 code=%d %+v", rc, r2)
	}
	if n := e.countOrderPayments(oid); n != 1 {
		t.Fatalf("查不清状态时不该换新单，现在有 %d 张支付单", n)
	}
	if st := e.paymentStatus(r1.PaymentNo); st != 0 {
		t.Fatalf("P1 应保持待支付（回调来了照常入账），得到 status=%d", st)
	}
	f.mu.Lock()
	nq := len(f.queries)
	f.mu.Unlock()
	if nq != 0 {
		t.Fatalf("没声明 query 的插件不该被调查单，调了 %d 次", nq)
	}
	if !handleGatewayPaid(e.ctx, "t_ext_noquery", r1.PaymentNo, "EXT"+r1.PaymentNo, "88.00") || e.orderStatus(oid) != 1 {
		t.Fatalf("P1 的回调应照常入账：order.status=%d", e.orderStatus(oid))
	}
}

// 声明了 query 的外部插件：照常查单，已付当场入账。
func TestPayOrder_ExternalPluginWithQuery_ReuseFailureSettlesPaid(t *testing.T) {
	e := newGwEnv(t)
	e.useSiteDomain(gwHost)
	f := e.useExtPay("t_ext_query", []string{"query"})
	oid := e.newOrder("88")
	r1, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: "t_ext_query"})
	if rc != code.OrderSuccess || r1.PaymentNo == "" {
		t.Fatalf("第一次付款：code=%d %+v", rc, r1)
	}
	f.mu.Lock()
	f.rejectNos[r1.PaymentNo] = true
	f.paid[r1.PaymentNo] = true
	f.mu.Unlock()
	r2, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: "t_ext_query"})
	if rc != code.OrderSuccess || r2.PayStatus != "paid" || r2.PaymentNo != r1.PaymentNo || e.orderStatus(oid) != 1 {
		t.Fatalf("能查单且已付：应当场入账：code=%d %+v order=%d", rc, r2, e.orderStatus(oid))
	}
}

// 外部插件的回调地址只能由本站给（它没有自己的回调地址配置项）。拼不出来（没配本站域名）时，
// 像微信、支付宝、易支付一样拒绝下单并说明要填什么，不带空回调地址去建单（cr-1210 pay-N2，复核-pay 问题 3）。
func TestExternalPlugin_NoNotifyURL_RefusesToCreate(t *testing.T) {
	e := newGwEnv(t)
	e.useSiteDomain("")
	f := e.useExtPay("t_ext_nonotify", nil)

	oid := e.newOrder("10")
	c := e.reqCtx("")
	_, rc := order_service.Get().PayOrder(e.ctx, c, &order.PayOrderReq{Id: oid, PayMethod: "t_ext_nonotify"})
	if rc != code.OrderPayFailed || !strings.Contains(string(c.Response.Body()), "APP_LICENSE_DOMAIN") {
		t.Fatalf("付订单：拼不出回调地址应拒绝并说明，code=%d body=%s", rc, c.Response.Body())
	}
	c = e.reqCtx("")
	_, rc = asset_service.Get().Recharge(e.ctx, c, &asset.RechargeReq{Amount: "10", PayMethod: "t_ext_nonotify"})
	if rc != code.RechargeFailed || !strings.Contains(string(c.Response.Body()), "APP_LICENSE_DOMAIN") {
		t.Fatalf("充值：拼不出回调地址应拒绝并说明，code=%d body=%s", rc, c.Response.Body())
	}
	f.mu.Lock()
	n := len(f.creates)
	f.mu.Unlock()
	if n != 0 {
		t.Fatalf("没有回调地址不该调插件建单，调了 %d 次", n)
	}

	// 配了本站域名：照常建单，回调地址是本站的
	e.useSiteDomain(gwHost)
	r, rc := order_service.Get().PayOrder(e.ctx, e.reqCtx(""), &order.PayOrderReq{Id: oid, PayMethod: "t_ext_nonotify"})
	if rc != code.OrderSuccess || r.PaymentNo == "" {
		t.Fatalf("配了本站域名应能下单：code=%d %+v", rc, r)
	}
	f.mu.Lock()
	got, _ := f.creates[len(f.creates)-1]["notify_url"].(string)
	f.mu.Unlock()
	if got != "http://"+gwHost+"/api/v1/payments/t_ext_nonotify/notify" {
		t.Fatalf("插件收到的回调地址不对：%q", got)
	}
}
