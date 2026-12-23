package payment_service

// 订单全额退款以后，用掉的优惠券没过期就退回来；部分退款不退；每张订单各退一次。

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/coupon_policy"
	"Printf/backend_template/pkg/code"
)

// couponOrder 一张用了券的订单：原价 100，券抵 12，应付 88。
func (e *gwEnv) couponOrder(cid int64) int64 {
	e.t.Helper()
	oid := e.newOrder("88")
	e.r4Exec(`UPDATE orders SET coupon_id = $2, total_amount = 100, discount_amount = 12 WHERE id = $1`, oid, cid)
	return oid
}

// usableCoupon 一张能用的满减券（抵 12）。
func (e *gwEnv) usableCoupon() int64 {
	e.t.Helper()
	cid := e.r4Coupon()
	e.t.Cleanup(func() { e.r4Exec(`UPDATE coupons SET order_id = NULL WHERE id = $1`, cid) })
	e.r4Exec(`UPDATE coupon_templates SET type = 'discount_amount' WHERE id = (SELECT template_id FROM coupons WHERE id = $1)`, cid)
	return cid
}

func (e *gwEnv) couponState(cid int64) string {
	return textOf(e, `SELECT status::text || CASE WHEN used_at IS NULL THEN '' ELSE ' used' END || CASE WHEN order_id IS NULL THEN '' ELSE ' order' END FROM coupons WHERE id = $1`, cid)
}

func (e *gwEnv) tryCoupon(cid int64) int {
	_, rc := coupon_policy.EvaluateCart(e.ctx, coupon_policy.EvalCartReq{Code: textOf(e, `SELECT code FROM coupons WHERE id = $1`, cid),
		TenantID: e.tenantID, Lines: []coupon_policy.CartLine{{Amount: "50"}}})
	return rc
}

const (
	couponFree = "1"
	couponUsed = "2 used order"
)

// 组合支付：退一部分、只退其中一笔，都不退券；两笔都退完，券退回来、还能再用。
func TestRefundCoupon_OnlyFullRefundReturns(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a := e.newSwPay("t_cpn_a")
	cid := e.usableCoupon()
	oid := e.couponOrder(cid)
	e.fund("30")
	r, rc := e.payWith("balance+"+a.name, oid)
	if rc != code.OrderSuccess || !handleGatewayPaid(e.ctx, a.name, r.PaymentNo, "T"+r.PaymentNo, "58.00") || e.couponState(cid) != couponUsed {
		t.Fatalf("前提：付清、券用掉了 code=%d 券=%s", rc, e.couponState(cid))
	}
	bal := textOf(e, `SELECT payment_no FROM payments WHERE related_type = 'order' AND related_id = $1 AND payment_method = 'balance' AND status = 1`, oid)
	for _, s := range []struct{ no, amt, want, notice string }{
		{bal, "10", couponUsed, ""}, {bal, "20", couponUsed, "order_partial"}, {r.PaymentNo, "58", couponFree, "coupon_returned"},
	} {
		if s.want == couponUsed && e.tryCoupon(cid) == code.CouponSuccess {
			t.Error("还没全退，券不能再用")
		}
		if _, rc, k := e.refundAll(s.no, s.amt); rc != code.RefundSuccess || e.couponState(cid) != s.want || strings.Join(k, ",") != s.notice {
			t.Errorf("退 %s：code=%d 券=%s 提示=%v，应为 %s %s", s.amt, rc, e.couponState(cid), k, s.want, s.notice)
		}
	}
	if rc := e.tryCoupon(cid); rc != code.CouponSuccess {
		t.Errorf("退回来的券应能再用，code=%d", rc)
	}
	if n := e.opsNoticeCount(e.orderNo(oid)); n != 0 {
		t.Errorf("退券不用管理员处理，不发提醒，得到 %d", n)
	}
}

// 券过期了、被作废了、被删了、模板停用了、又被改到别的单上：都不挡退款，也不报错。
func TestRefundCoupon_UnreturnableNeverBlocks(t *testing.T) {
	for _, c := range []struct{ name, sql, want, notice string }{
		{"过期了", `UPDATE coupons SET valid_to = NOW() - interval '1 minute' WHERE id = $1`, couponUsed, "coupon_expired"},
		{"被作废了", `UPDATE coupons SET status = 4 WHERE id = $1`, "4 used order", ""},
		{"被删了", `DELETE FROM coupons WHERE id = $1`, "", ""},
		{"模板停用了", `UPDATE coupon_templates SET status = 0 WHERE id = (SELECT template_id FROM coupons WHERE id = $1)`, couponFree, "coupon_returned"},
		{"记在别的单上", `UPDATE coupons SET order_id = NULL WHERE id = $1`, "2 used", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			e.cleanRefunds()
			cid := e.usableCoupon()
			oid := e.couponOrder(cid)
			e.fund("88")
			no := e.payBalance(oid)
			e.r4Exec(c.sql, cid)
			_, rc, k := e.refundAll(no, "88")
			if rc != code.RefundSuccess || e.orderStatus(oid) != 3 || e.cashBalance() != "88.00" || strings.Join(k, ",") != c.notice {
				t.Errorf("退款不应受影响：code=%d 订单=%d 余额=%s 提示=%v", rc, e.orderStatus(oid), e.cashBalance(), k)
			}
			if c.want != "" && e.couponState(cid) != c.want {
				t.Errorf("券=%s，应为 %s", e.couponState(cid), c.want)
			}
		})
	}
}

// 每张订单各退一次：退回来以后用在第二张订单上，第二张也全退，券再退回一次；到期了就不退。
func TestRefundCoupon_OncePerOrder(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	cid := e.usableCoupon()
	for i, want := range []struct{ state, notice string }{{couponFree, "coupon_returned"}, {couponFree, "coupon_returned"}, {couponUsed, "coupon_expired"}} {
		oid := e.couponOrder(cid)
		e.fund("88")
		no := e.payBalance(oid)
		if e.couponState(cid) != couponUsed {
			t.Fatalf("前提：第 %d 张单用了券，券=%s", i+1, e.couponState(cid))
		}
		if want.notice == "coupon_expired" {
			e.r4Exec(`UPDATE coupons SET valid_to = NOW() - interval '1 minute' WHERE id = $1`, cid)
		}
		if _, _, k := e.refundAll(no, "88"); e.couponState(cid) != want.state || !sameKeys(k, want.notice) {
			t.Errorf("第 %d 张单退完：券=%s 提示=%v，应为 %s %s", i+1, e.couponState(cid), k, want.state, want.notice)
		}
	}
}

// 两笔退款同时通过、同时又有人拿这张券下单付款：券只退一次，不会把别的单正在用的券又放出来。
func TestRefundCoupon_ConcurrentRefundsReturnOnce(t *testing.T) {
	for round := 0; round < 5; round++ {
		t.Run(fmt.Sprint(round), func(t *testing.T) {
			e := newGwEnv(t)
			e.cleanRefunds()
			cid := e.usableCoupon()
			oid := e.couponOrder(cid)
			e.fund("88")
			no := e.payBalance(oid)
			var rids []int64
			for _, amt := range []string{"40", "48"} {
				if rc := e.r4Customer(no, amt, "balance"); rc != code.RefundSuccess {
					t.Fatalf("申请退款 code=%d", rc)
				}
				rids = append(rids, e.r4Last(no))
			}
			var wg sync.WaitGroup
			for _, rid := range append(rids, rids...) { // 每张还各点两次
				wg.Add(1)
				go func() { defer wg.Done(); e.r4Approve(rid) }()
			}
			wg.Wait()
			if e.orderStatus(oid) != 3 || e.cashBalance() != "88.00" || e.couponState(cid) != couponFree {
				t.Fatalf("订单=%d 余额=%s 券=%s", e.orderStatus(oid), e.cashBalance(), e.couponState(cid))
			}
			// 用到第二张单上以后，第一张单再怎么重放联动，都不会把券又放出来
			oid2 := e.couponOrder(cid)
			e.payBalance(oid2)
			for _, rid := range rids {
				applyRefundSideEffects(e.ctx, rid)
			}
			if e.couponState(cid) != couponUsed || e.orderStatus(oid2) != 1 {
				t.Errorf("第二张单在用的券被放出来了：券=%s 订单2=%d", e.couponState(cid), e.orderStatus(oid2))
			}
		})
	}
}

// 系统自动退款退完整单，也退券；对照：退「没算进订单」的那笔多收的钱，不退券。
func TestRefundCoupon_AutoRefundAndUnapplied(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	cid := e.usableCoupon()
	oid := e.couponOrder(cid)
	e.fund("88")
	e.payBalance(oid)
	dup := e.r4Payment(oid, 1, `{"duplicate_of": "X", "duplicate_reason": "order_paid"}`)
	if _, rc, _ := e.refundAll(dup, "88"); rc != code.RefundSuccess || e.couponState(cid) != couponUsed || e.orderStatus(oid) != 1 {
		t.Errorf("退多收的钱：code=%d 券=%s 订单=%d", rc, e.couponState(cid), e.orderStatus(oid))
	}
	for i, s := range []struct{ amt, want string }{{"40", couponUsed}, {"48", couponFree}} {
		if _, err := RefundOrderPartToBalance(e.ctx, oid, s.amt, "没办成", fmt.Sprintf("[t:%d:%d]", oid, i)); err != nil {
			t.Fatal(err)
		}
		if e.couponState(cid) != s.want {
			t.Errorf("自动退 %s：券=%s，应为 %s", s.amt, e.couponState(cid), s.want)
		}
	}
}

// 没领过、直接填码用掉的公共券：退回来归这个客户，不放回公共池。
func TestRefundCoupon_PublicCodeGoesToCustomer(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	cid := e.usableCoupon()
	e.r4Exec(`UPDATE coupons SET tenant_id = NULL WHERE id = $1`, cid)
	oid := e.couponOrder(cid)
	e.fund("88")
	e.refundAll(e.payBalance(oid), "88")
	if got := textOf(e, `SELECT COALESCE(tenant_id, 0)::text FROM coupons WHERE id = $1`, cid); got != fmt.Sprint(e.tenantID) || e.couponState(cid) != couponFree {
		t.Errorf("券归 %s（应为 %d），状态 %s", got, e.tenantID, e.couponState(cid))
	}
}

// 「这张券退回过了」记在订单 extra 里：管理员改订单备注、附加信息时盖不掉，否则同一张订单能再退一次。
func TestRefundCoupon_ReturnedMarkKept(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	cid := e.usableCoupon()
	oid := e.couponOrder(cid)
	e.fund("88")
	e.refundAll(e.payBalance(oid), "88")
	mark := func() string {
		return textOf(e, `SELECT COALESCE(extra->>'coupon_returned', '') FROM orders WHERE id = $1`, oid)
	}
	before := mark()
	if before == "" {
		t.Fatal("前提：退了券要有标记")
	}
	if !repo.NewOrderRepo().UpdateRemarks(e.ctx, oid, nil, nil, map[string]any{"coupon_returned": nil, "note": "x"}) {
		t.Fatal("改附加信息失败")
	}
	if got := mark(); got != before {
		t.Errorf("标记被盖成了 %q，应还是 %q", got, before)
	}
	// 有标记的订单，就算券又记回它名下，也不再退第二次
	e.r4Exec(`UPDATE coupons SET status = 2, order_id = $2 WHERE id = $1`, cid, oid)
	if p := settleOrderRefund(e.ctx, oid, "test", false); p == nil || p.coupon != 0 || e.couponState(cid) == couponFree {
		t.Errorf("同一张订单退了第二次：%+v 券=%s", p, e.couponState(cid))
	}
	if got := textOf(e, `SELECT extra->>'note' FROM orders WHERE id = $1`, oid); got != "x" {
		t.Errorf("别的键照常能改，得到 %q", got)
	}
}
