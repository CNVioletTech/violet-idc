package order_service_test

// 后台给待支付订单换付款周期：续费单、升配单不让换；用了券的新购单，券还能用就留着。

import (
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// annual 给商品加一张年付方案。
func (s *shop) annual(pid int64, price string) {
	s.Exec(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		VALUES ($1, '年付', 'prepaid', 'annually', $2::numeric, 'CNY', 10, 1)`, pid, price)
}

// adjust 后台改单。cycle、payable 为空就是不改这一项。
func (s *shop) adjust(oid int64, cycle, payable string) (*order.AdminAdjustOrderResp, int) {
	c := app.NewContext(1)
	c.Set("admin_id", int64(7))
	req := &order.AdminAdjustOrderReq{Id: oid, Reason: "客户要求"}
	if cycle != "" {
		req.BillingCycle = &cycle
	}
	if payable != "" {
		req.PayableAmount = &payable
	}
	return order_service.Get().AdminAdjustOrder(s.Ctx, c, req)
}

// orderRow 订单和明细里跟钱、周期有关的几列，用来看改没改。
func (s *shop) orderRow(oid int64) (out string) {
	s.T.Helper()
	if err := globals.DB.Pool.QueryRow(s.Ctx, `
		SELECT concat_ws(' ', o.status, o.total_amount, o.discount_amount, o.payable_amount, o.adjustment_amount, COALESCE(o.coupon_id, 0),
		       oi.billing_cycle, oi.unit_price, oi.amount, md5(oi.pricing_snapshot::text), COALESCE(o.admin_notes, ''))
		  FROM orders o JOIN order_items oi ON oi.order_id = o.id WHERE o.id = $1`, oid).Scan(&out); err != nil {
		s.T.Fatal(err)
	}
	return out
}

func TestAdjustCycle_RenewAndUpgradeOrders(t *testing.T) {
	s := newShop(t, "adjcyc")
	pid := s.server("10")
	s.annual(pid, "100")
	for _, k := range []struct {
		name string
		open func(si int64) int64
	}{
		{"续费单", func(si int64) int64 { oid, _ := s.mustRenewOrder(si, 1); return oid }},
		{"升配单", func(si int64) int64 {
			oid, _ := s.mustUpgradeOrder(si, map[string]any{"cpu": float64(8)})
			return oid
		}},
	} {
		t.Run(k.name, func(t *testing.T) {
			s.on(t)
			si := s.buy(pid, smallServer, 1)
			before := s.state(si)
			oid := k.open(si)
			row := s.orderRow(oid)
			for _, a := range []struct{ cycle, payable string }{{"annually", ""}, {"4", ""}, {"annually", "840"}, {"quarterly", ""}} {
				if _, rc := s.adjust(oid, a.cycle, a.payable); rc != code.OrderAdjustCycleNotAllowed {
					t.Errorf("换成 %s（应付 %q）：code=%d，应为 %d", a.cycle, a.payable, rc, code.OrderAdjustCycleNotAllowed)
				}
			}
			if got := s.orderRow(oid); got != row {
				t.Errorf("没换成，订单不该有变化：\n%s\n%s", row, got)
			}
			// 对照：只改价照常，周期原样传过来也不算换；改完能付，付完照原来的周期办
			for _, a := range []struct{ cycle, payable string }{{"", "50"}, {"monthly", "45"}, {"1", "40"}} {
				r, rc := s.adjust(oid, a.cycle, a.payable)
				if rc != code.OrderSuccess || r.Order.PayableAmount != a.payable+".00" {
					t.Fatalf("只改价（周期 %q）：code=%d", a.cycle, rc)
				}
			}
			s.mustPay(oid)
			after := s.state(si)
			if k.name == "续费单" {
				near(t, "续了几天", fmt.Sprint(int(after.Expires.Sub(before.Expires).Hours()/24)), "30", "1.5")
				if after.Price != before.Price {
					t.Errorf("续费不该动单价：%s → %s", before.Price, after.Price)
				}
			} else if !after.Expires.Equal(before.Expires) || s.spec(si, "cpu") != "8" {
				t.Errorf("升配结果不对：cpu=%s 到期 %v → %v", s.spec(si, "cpu"), before.Expires, after.Expires)
			}
		})
	}
}

// coupon 建一张模板和一张发给这个客户的券，返回券码。
func (s *shop) coupon(typ, value, min string) string {
	s.T.Helper()
	tpl := s.ID(`INSERT INTO coupon_templates (name, type, value, min_order_amount, status, valid_days, max_uses_per_user)
		VALUES ($1, $2, $3, $4, 1, 30, 1) RETURNING id`, "adj-"+s.Sfx, typ, value, min)
	s.Later(fmt.Sprintf(`DELETE FROM coupon_templates WHERE id = %d`, tpl))
	s.Later(fmt.Sprintf(`DELETE FROM coupons WHERE template_id = %d`, tpl))
	c := fmt.Sprintf("ADJ%s%d", s.Sfx, tpl)
	s.ID(`INSERT INTO coupons (template_id, tenant_id, code, status, valid_from, valid_to)
		VALUES ($1, $2, $3, 1, NOW() - INTERVAL '1 day', NOW() + INTERVAL '10 days') RETURNING id`, tpl, s.tid, c)
	return c
}

// 月付 100、年付 1000 的商品，用券下单。
func (s *shop) orderWithCoupon(pid int64, cycle int32, coupon string) (int64, string, int) {
	resp, rc := order_service.Get().CreateOrder(s.Ctx, s.Req(s.uid, s.tid), &order.CreateOrderReq{ProductId: pid, Specs: specsOf(map[string]any{}),
		BillingType: 1, BillingCycle: p32(cycle), CouponCode: &coupon})
	if rc != code.OrderSuccess {
		return 0, "", rc
	}
	return resp.OrderId, resp.PayableAmount, rc
}

func TestAdjustCycle_Coupon(t *testing.T) {
	s := newShop(t, "adjcp")
	pid := s.Product("manual", nil, "100")
	s.annual(pid, "1000")
	couponOf := func(oid int64) (id int64, st int) {
		_ = globals.DB.Pool.QueryRow(s.Ctx, `SELECT COALESCE(o.coupon_id, 0), COALESCE(c.status, 0) FROM orders o LEFT JOIN coupons c ON c.id = o.coupon_id WHERE o.id = $1`, oid).Scan(&id, &st)
		return id, st
	}
	open := func(t *testing.T, cycle int32, cc, want string) int64 {
		t.Helper()
		oid, amt, rc := s.orderWithCoupon(pid, cycle, cc)
		if rc != code.OrderSuccess || amt != want {
			t.Fatalf("前提：用券下单 code=%d 应付 %s，应为 %s", rc, amt, want)
		}
		return oid
	}
	// check 换成 cycle 以后应付多少、券还在不在
	check := func(t *testing.T, oid int64, cycle, want string, kept bool) {
		t.Helper()
		r, rc := s.adjust(oid, cycle, "")
		if rc != code.OrderSuccess {
			t.Fatalf("换周期 code=%d", rc)
		}
		id, _ := couponOf(oid)
		if r.Order.PayableAmount != want || (id > 0) != kept || (r.Warning == "") != kept {
			t.Errorf("换成 %s：应付 %s（应为 %s），券 %d（应留着=%v），提示 %q", cycle, r.Order.PayableAmount, want, id, kept, r.Warning)
		}
	}
	run := func(name string, f func(t *testing.T)) { t.Run(name, func(t *testing.T) { s.on(t); f(t) }) }

	run("减 20 元的券：月付换年付、再换回来，都留着", func(t *testing.T) {
		cc := s.coupon("discount_amount", "20", "0")
		oid := open(t, 1, cc, "80.00")
		check(t, oid, "annually", "980.00", true)
		check(t, oid, "monthly", "80.00", true)
		check(t, oid, "annually", "980.00", true)
		// 这张券还占着，别的单不能再用
		if _, _, rc := s.orderWithCoupon(pid, 1, cc); rc != code.CouponUsed {
			t.Errorf("同一张券又下了一单 code=%d，应为 %d", rc, code.CouponUsed)
		}
		s.mustPay(oid)
		if _, st := couponOf(oid); st != 2 {
			t.Errorf("付完券应核销，status=%d", st)
		}
	})
	run("九折券：按新周期的金额重算", func(t *testing.T) {
		check(t, open(t, 1, s.coupon("discount_rate", "10", "0"), "90.00"), "annually", "900.00", true)
	})
	run("改过价的：调整额和券都留着", func(t *testing.T) {
		oid := open(t, 1, s.coupon("discount_amount", "20", "0"), "80.00")
		if _, rc := s.adjust(oid, "", "75"); rc != code.OrderSuccess {
			t.Fatal(rc)
		}
		check(t, oid, "annually", "975.00", true)
	})
	run("对照：换完不够用券门槛，去掉", func(t *testing.T) {
		check(t, open(t, 4, s.coupon("discount_amount", "20", "500"), "980.00"), "monthly", "100.00", false)
	})
	run("对照：券已作废，去掉", func(t *testing.T) {
		cc := s.coupon("discount_amount", "20", "0")
		oid := open(t, 1, cc, "80.00")
		s.Exec(`UPDATE coupons SET status = 4 WHERE code = $1`, cc)
		check(t, oid, "annually", "1000.00", false)
	})
	run("对照：券还挂在另一张有效订单上，去掉", func(t *testing.T) {
		cc := s.coupon("discount_amount", "20", "0")
		oid := open(t, 1, cc, "80.00")
		other, _, rc := s.order(pid, map[string]any{}, 1)
		if rc != code.OrderSuccess {
			t.Fatal(rc)
		}
		s.Exec(`UPDATE orders SET coupon_id = (SELECT id FROM coupons WHERE code = $1) WHERE id = $2`, cc, other)
		check(t, oid, "annually", "1000.00", false)
	})
}
