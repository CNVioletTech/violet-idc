package payment_service

// 客户传过付款凭证、或财务已经开始审的对公转账 / USDT 订单，到付款时限先不取消（pay-17）；
// 但有上限：过了付款时限再等 7 天还没人处理就照样取消，冻结的余额、占着的优惠券都放开。

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/coupon_policy"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/route/param"
)

// giveVoucher 走客户真实的「上传凭证」接口。
func (e *gwEnv) giveVoucher(no string) string {
	e.t.Helper()
	c := e.reqCtx("")
	c.Params = append(c.Params, param.Param{Key: "paymentNo", Value: no})
	c.Request.SetBody([]byte(`{"voucher_url":"https://example.com/v.png","note":"已转账"}`))
	SubmitPaymentVoucher(e.ctx, c)
	if !strings.Contains(string(c.Response.Body()), `"success":true`) {
		e.t.Fatalf("前提：传凭证应成功：%s", c.Response.Body())
	}
	return string(c.Response.Body())
}

// startApproval 审批中心已经开始审这张支付单（多步审批里第一步过了）。
func (e *gwEnv) startApproval(no string) {
	e.t.Helper()
	id := e.paymentID(no)
	e.r4Exec(`INSERT INTO approval_progress (biz_type, biz_id, steps, current_step, status) VALUES ('offline_payment', $1, '[{"name":"一审"},{"name":"二审"}]', 2, 'pending')`, id)
	e.t.Cleanup(func() {
		e.r4Exec(`DELETE FROM approval_progress WHERE biz_type = 'offline_payment' AND biz_id = $1`, id)
	})
}

func TestVoucherHold_NotCancelledAtDeadline(t *testing.T) {
	for _, c := range []struct {
		name, method string
		approval     bool
	}{{"对公转账传了凭证", "offline", false}, {"USDT传了凭证", "usdt", false}, {"没传凭证但已经开始审", "offline", true}} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			oid := e.newOrder("100")
			no := e.insertPending(oid, c.method, "100")
			if c.approval {
				e.startApproval(no)
			} else {
				e.giveVoucher(no)
			}
			for _, ago := range []string{"1 minute", "6 days"} {
				e.expireOrder(oid, ago)
				order_service.CancelExpiredOrders(e.ctx)
				if o, p := e.orderStatus(oid), e.paymentStatus(no); o != 0 || p != 0 {
					t.Fatalf("过时限 %s：钱可能已经转出来了，订单、支付单都应保留待支付，得到 订单=%d 支付单=%d", ago, o, p)
				}
			}
			if rc := ConfirmPaymentReceived(e.ctx, e.paymentID(no), 7, "BANK-1", ""); rc != code.PaymentModSuccess {
				t.Fatalf("确认收款 code=%d", rc)
			}
			if e.orderStatus(oid) != 1 || e.duplicateReason(no) != "" {
				t.Errorf("财务第二天确认到账，订单应付清：订单=%d 没算进订单的原因=%q", e.orderStatus(oid), e.duplicateReason(no))
			}
		})
	}
}

// 等确认的这几天，订单用的优惠券仍算占用：别的单不能拿去用，不然财务确认时券没了，这笔钱反而算不进订单。
// 到了上限还没人处理：订单取消，冻结的余额退回，券可以再用，给管理员发提醒。
func TestVoucherHold_CouponAndLimit(t *testing.T) {
	e := newGwEnv(t)
	e.enableManualChannels()
	cid := e.r4Coupon()
	e.t.Cleanup(func() { e.r4Exec(`UPDATE coupons SET order_id = NULL WHERE id = $1`, cid) })
	e.r4Exec(`UPDATE coupon_templates SET type = 'discount_amount' WHERE id = (SELECT template_id FROM coupons WHERE id = $1)`, cid)
	couponCode := textOf(e, `SELECT code FROM coupons WHERE id = $1`, cid)
	use := func() int {
		_, rc := coupon_policy.EvaluateCart(e.ctx, coupon_policy.EvalCartReq{Code: couponCode, TenantID: e.tenantID, Lines: []coupon_policy.CartLine{{ProductID: 0, Amount: "50"}}})
		return rc
	}
	mk := func() (int64, string) {
		oid := e.newOrder("88")
		e.r4Exec(`UPDATE orders SET coupon_id = $2, total_amount = 100, discount_amount = 12 WHERE id = $1`, oid, cid)
		r, rc := e.payWith("balance+offline", oid)
		if rc != code.OrderSuccess || r.Amount != "58.00" || e.cashBalance() != "0.00" {
			t.Fatalf("前提：余额 30 冻住，差额 58 走对公：code=%d %+v 余额 %s", rc, r, e.cashBalance())
		}
		return oid, r.PaymentNo
	}
	if rc := use(); rc != code.CouponSuccess {
		t.Fatalf("前提：券能用，code=%d", rc)
	}
	e.seedCash("30")

	oid, no := mk()
	e.giveVoucher(no)
	e.expireOrder(oid, "1 minute")
	order_service.CancelExpiredOrders(e.ctx)
	order_service.CancelExpiredOrders(e.ctx)
	if rc := use(); rc == code.CouponSuccess {
		t.Error("订单还在等财务确认，这张券不能再给别的订单用")
	}
	if n := e.opsNoticeCount(e.orderNo(oid)); n != 1 {
		t.Errorf("过了付款时限还在等确认，应提醒管理员一次（跑几轮都只一次），得到 %d 次", n)
	}
	all := strings.Join(e.opsNoticeContents(e.orderNo(oid)), "\n")
	if !strings.Contains(all, "凭证") || !strings.Contains(all, no) {
		t.Errorf("提醒应说清哪张支付单传了凭证在等确认：%s", all)
	}

	// 重新传一次凭证不会把上限往后推
	e.expireOrder(oid, "7 days 1 minute")
	e.giveVoucher(no)
	order_service.CancelExpiredOrders(e.ctx)
	if o, p := e.orderStatus(oid), e.paymentStatus(no); o != 2 || p != 3 {
		t.Fatalf("过了上限应照样取消：订单=%d 支付单=%d", o, p)
	}
	if e.cashBalance() != "30.00" {
		t.Errorf("取消后冻结的 30 应退回，余额 %s", e.cashBalance())
	}
	if rc := use(); rc != code.CouponSuccess {
		t.Errorf("取消后券应能再用，code=%d", rc)
	}
	if n := e.opsNoticeCount(e.orderNo(oid)); n != 2 {
		t.Errorf("到上限取消时应再提醒一次，共 2 次，得到 %d 次", n)
	}
}

// 等财务确认的这几天里券到期了：客户早就按券后价转了账，照样算进订单；没传凭证的单不享受这一条。
func TestVoucherHold_CouponExpiredWhileWaiting(t *testing.T) {
	for _, voucher := range []bool{true, false} {
		t.Run(fmt.Sprintf("传过凭证=%v", voucher), func(t *testing.T) {
			e := newGwEnv(t)
			cid := e.r4Coupon()
			e.t.Cleanup(func() { e.r4Exec(`UPDATE coupons SET order_id = NULL WHERE id = $1`, cid) })
			oid := e.newOrder("88")
			e.r4Exec(`UPDATE orders SET coupon_id = $2, total_amount = 100, discount_amount = 12, created_at = NOW() - interval '2 days' WHERE id = $1`, oid, cid)
			no := e.insertPending(oid, "offline", "88")
			if voucher {
				e.giveVoucher(no)
			}
			e.expireOrder(oid, "1 day")
			e.r4Exec(`UPDATE coupons SET valid_to = NOW() - interval '1 hour' WHERE id = $1`, cid)
			if rc := ConfirmPaymentReceived(e.ctx, e.paymentID(no), 7, "BANK-2", ""); rc != code.PaymentModSuccess {
				t.Fatalf("确认收款 code=%d", rc)
			}
			want, reason := 1, ""
			if !voucher {
				want, reason = 0, "coupon_failed"
			}
			if e.orderStatus(oid) != want || e.duplicateReason(no) != reason {
				t.Errorf("传过凭证=%v：订单=%d 没算进订单的原因=%q，应为 %d %q", voucher, e.orderStatus(oid), e.duplicateReason(no), want, reason)
			}
		})
	}
}

// 几种提前放开的办法：财务驳回（下一轮就取消）、客户自己取消。
func TestVoucherHold_ReleasedByRejectOrCancel(t *testing.T) {
	e := newGwEnv(t)
	oid := e.newOrder("100")
	no := e.insertPending(oid, "offline", "100")
	e.giveVoucher(no)
	e.expireOrder(oid, "1 day")
	order_service.CancelExpiredOrders(e.ctx)
	if closed, err := order_service.ClosePendingPayment(e.ctx, e.paymentID(no), "[驳回]", "凭证不对"); err != nil || !closed {
		t.Fatalf("驳回：%v %v", closed, err)
	}
	order_service.CancelExpiredOrders(e.ctx)
	if e.orderStatus(oid) != 2 {
		t.Errorf("凭证被驳回、付款时限也过了，应取消：订单=%d", e.orderStatus(oid))
	}

	oid = e.newOrder("100")
	no = e.insertPending(oid, "offline", "100")
	e.giveVoucher(no)
	e.expireOrder(oid, "1 day")
	if _, rc := order_service.Get().CancelOrder(e.ctx, e.reqCtx(""), &order.CancelOrderReq{Id: oid}); rc != code.OrderSuccess {
		t.Errorf("客户自己要取消的照常能取消，code=%d", rc)
	}
	if o, p := e.orderStatus(oid), e.paymentStatus(no); o != 2 || p != 3 {
		t.Errorf("客户取消后 订单=%d 支付单=%d", o, p)
	}
}

// 传过凭证以后又点了一下别的付款方式（没付）：对公单要留着，订单照样等财务。通过、驳回、真用新渠道付了，都要对。
func TestVoucherHold_SwitchChannelKeepsVoucher(t *testing.T) {
	for _, c := range []struct {
		name string
		then func(e *gwEnv, off, other string)
		// 最后的订单状态、对公单状态、对公单没算进订单的原因
		order, offline int
		why            string
	}{
		{"财务通过", func(e *gwEnv, off, _ string) {
			if rc := ConfirmPaymentReceived(e.ctx, e.paymentID(off), 7, "BANK", ""); rc != code.PaymentModSuccess {
				e.t.Fatalf("确认收款 code=%d", rc)
			}
		}, 1, 1, ""},
		{"财务驳回", func(e *gwEnv, off, _ string) {
			if ok, err := order_service.ClosePendingPayment(e.ctx, e.paymentID(off), "[驳回]", "没收到款"); err != nil || !ok {
				e.t.Fatalf("驳回 %v %v", ok, err)
			}
			order_service.CancelExpiredOrders(e.ctx)
		}, 2, 3, ""},
		{"真用新渠道付了，财务又确认对公的", func(e *gwEnv, off, other string) {
			if !handleGatewayPaid(e.ctx, "t_vh_sw", other, "T"+other, "100.00") || e.orderStatus(e.orderOf(off)) != 1 || e.paymentStatus(off) != 3 {
				e.t.Fatalf("新渠道付清：对公单=%d，应随之关掉", e.paymentStatus(off))
			}
			ConfirmPaymentReceived(e.ctx, e.paymentID(off), 7, "BANK", "")
		}, 1, 1, "多收"},
		{"后来用余额付清了", func(e *gwEnv, off, _ string) {
			e.expireOrder(e.orderOf(off), "-1 hour") // 还没到付款时限
			e.fund("100")
			if _, rc := e.payWith("balance", e.orderOf(off)); rc != code.OrderSuccess {
				e.t.Fatalf("余额付清 code=%d", rc)
			}
		}, 1, 3, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			e.enableManualChannels()
			a := e.newSwPay("t_vh_sw")
			oid := e.newOrder("100")
			r, rc := e.payWith("offline", oid)
			if rc != code.OrderSuccess {
				t.Fatalf("前提：选对公 code=%d", rc)
			}
			e.giveVoucher(r.PaymentNo)
			r2, rc := e.payWith(a.name, oid)
			if rc != code.OrderSuccess {
				t.Fatalf("前提：点别的渠道 code=%d", rc)
			}
			if st := e.paymentStatus(r.PaymentNo); st != 0 {
				t.Fatalf("换渠道把传过凭证的对公单关掉了（状态 %d）", st)
			}
			e.expireOrder(oid, "11 minutes")
			order_service.CancelExpiredOrders(e.ctx)
			if st := e.orderStatus(oid); st != 0 {
				t.Fatalf("过了时限、还在等财务，订单=%d，不该取消", st)
			}
			c.then(e, r.PaymentNo, r2.PaymentNo)
			if o, p, why := e.orderStatus(oid), e.paymentStatus(r.PaymentNo), e.duplicateReason(r.PaymentNo); o != c.order || p != c.offline || (why != "") != (c.why != "") {
				t.Errorf("订单=%d 对公单=%d 没算进订单的原因=%q，应为 %d %d %q", o, p, why, c.order, c.offline, c.why)
			}
		})
	}
}

func (e *gwEnv) orderOf(no string) int64 {
	id, _ := strconv.ParseInt(textOf(e, `SELECT related_id::text FROM payments WHERE payment_no = $1`, no), 10, 64)
	return id
}

// 超时任务刚挑完要取消的单，客户这一刻传了凭证：取消前会再看一眼，订单留下。
func TestVoucherHold_UploadedWhileCancelling(t *testing.T) {
	e := newGwEnv(t)
	oid := e.newOrder("100")
	no := e.insertPending(oid, "offline", "100")
	e.expireOrder(oid, "11 minutes")
	tx, err := globals.DB.Pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(e.ctx, `UPDATE payments SET callback_data = COALESCE(callback_data, '{}'::jsonb) || '{"voucher_url":"https://example.com/v.png"}' WHERE payment_no = $1`, no); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); order_service.CancelExpiredOrders(e.ctx) }()
	e.waitBlocked("SELECT id FROM payments WHERE related_type = 'order'", 1) // 已经挑完单，在等支付单的锁
	if err := tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	if o, p := e.orderStatus(oid), e.paymentStatus(no); o != 0 || p != 0 {
		t.Errorf("订单=%d 支付单=%d，刚传了凭证，都应还是待支付", o, p)
	}
}

// 对照：没传凭证的对公单、传了「凭证」的在线渠道单（能向网关查单，没付就是没付），到时限照常取消。
func TestVoucherHold_OthersStillCancelled(t *testing.T) {
	e := newGwEnv(t)
	a := e.newSwPay("t_vh_a")
	for _, m := range []string{"offline", a.name} {
		oid := e.newOrder("100")
		no := e.insertPending(oid, m, "100")
		if m == a.name {
			e.giveVoucher(no)
		}
		e.expireOrder(oid, "1 minute")
		order_service.CancelExpiredOrders(e.ctx)
		if o, p := e.orderStatus(oid), e.paymentStatus(no); o != 2 || p != 3 {
			t.Errorf("%s 应照常取消：订单=%d 支付单=%d", m, o, p)
		}
	}
}

// 告诉客户和财务能等到什么时候：传凭证的回包、订单详情的 extra.voucher_hold_until（只有真在等的才有）。
func TestVoucherHold_TellsUntil(t *testing.T) {
	e := newGwEnv(t)
	oid := e.newOrder("100")
	no := e.insertPending(oid, "offline", "100")
	get := func() string {
		info, rc := order_service.Get().GetOrder(e.ctx, e.reqCtx(""), &order.GetOrderReq{Id: oid})
		if rc != code.OrderSuccess {
			t.Fatalf("订单详情 code=%d", rc)
		}
		return info.GetExtra().GetFields()["voucher_hold_until"].GetStringValue()
	}
	if s := get(); s != "" {
		t.Errorf("没传凭证不该有 voucher_hold_until：%q", s)
	}
	want := textOf(e, `SELECT to_char(expires_at + interval '7 days', 'YYYY-MM-DD"T"HH24:MI') FROM orders WHERE id = $1`, oid)
	if body := e.giveVoucher(no); !strings.Contains(body, fmt.Sprintf(`"hold_until":"%s`, want)) {
		t.Errorf("传完凭证应告诉客户订单保留到 %s：%s", want, body)
	}
	if s := get(); !strings.HasPrefix(s, want) {
		t.Errorf("订单详情应带保留到什么时候：%q，应为 %s", s, want)
	}
}

// 传过凭证、还没确认的订单，客户或管理员自己取消：支付单一关，「线下入款」里就没这一笔了，得提醒管理员去核对钱。
// 没传过凭证的照旧不提醒。
func TestVoucherHold_ManualCancelTellsAdmin(t *testing.T) {
	for _, c := range []struct {
		name           string
		voucher, admin bool
		want           string
	}{{"客户取消", true, false, "已被客户取消"}, {"后台取消", true, true, "已在后台取消"}, {"没传凭证", false, false, ""}} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			oid := e.newOrder("100")
			no := e.insertPending(oid, "offline", "100")
			if c.voucher {
				e.giveVoucher(no)
			}
			var rc int
			if c.admin {
				_, rc = order_service.Get().AdminCancelOrder(e.ctx, e.reqCtx(""), &order.AdminCancelOrderReq{Id: oid})
			} else {
				_, rc = order_service.Get().CancelOrder(e.ctx, e.reqCtx(""), &order.CancelOrderReq{Id: oid})
			}
			if o, p := e.orderStatus(oid), e.paymentStatus(no); rc != code.OrderSuccess || o != 2 || p != 3 {
				t.Fatalf("应取消订单、关掉支付单：code=%d 订单=%d 支付单=%d", rc, o, p)
			}
			want := 0
			if c.voucher {
				want = 1
			}
			if n := e.opsNoticeCount(e.orderNo(oid)); n != want {
				t.Fatalf("应提醒管理员 %d 次，得到 %d 次", want, n)
			}
			all := strings.Join(e.opsNoticeContents(e.orderNo(oid)), "\n")
			if c.voucher && (!strings.Contains(all, no) || !strings.Contains(all, "请核对这笔钱到了没有")) {
				t.Errorf("提醒应说清哪张支付单、怎么核对：%s", all)
			}
		})
	}
}
