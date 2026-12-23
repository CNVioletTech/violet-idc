package order_service_test

// 续费单、升配单开好以后机器变了，旧单不能再按原价付；没变的照常能付。

import (
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/pkg/code"
)

// refused 这张单付不了：回 want，余额不动，订单还是待支付。
func (s *shop) refused(oid int64, want int) {
	s.T.Helper()
	before := s.balance()
	if rc := s.pay(oid); rc != want {
		s.T.Errorf("付旧单 code=%d，应为 %d", rc, want)
	}
	if after := s.balance(); after != before {
		s.T.Errorf("没付成却动了余额：%s → %s", before, after)
	}
	if st := s.orderStatus(oid); st != 0 {
		s.T.Errorf("旧单状态 %d，应还是待支付", st)
	}
}

func (s *shop) mustRenewOrder(si int64, periods int32) (int64, string) {
	s.T.Helper()
	oid, amt, rc := s.renewOrder(si, periods)
	if rc != code.Success {
		s.T.Fatalf("续费下单 code=%d", rc)
	}
	return oid, amt
}

func (s *shop) mustUpgradeOrder(si int64, specs map[string]any) (int64, string) {
	s.T.Helper()
	oid, amt, rc := s.upgradeOrder(si, specs)
	if rc != code.Success || oid == 0 {
		s.T.Fatalf("升配下单 code=%d 订单=%d", rc, oid)
	}
	return oid, amt
}

func TestStaleOrder(t *testing.T) {
	s := newShop(t, "stale")
	pid := s.server("10")
	run := func(name string, f func(t *testing.T, si int64)) {
		t.Run(name, func(t *testing.T) {
			s.on(t)
			f(t, s.buy(pid, smallServer, 1))
		})
	}

	// 两个方向
	run("先开续费单再升配", func(t *testing.T, si int64) {
		old, amt := s.mustRenewOrder(si, 12)
		if amt != "714.00" { // 70×12×0.85
			t.Fatalf("前提：旧续费单 %s", amt)
		}
		up, _ := s.mustUpgradeOrder(si, midServer)
		s.mustPay(up)
		s.refused(old, code.OrderInstanceChanged)
		if again, amt := s.mustRenewOrder(si, 12); amt != "3774.00" { // 370×12×0.85
			t.Errorf("重新下的续费单 %s，应为 3774.00", amt)
		} else {
			s.mustPay(again)
		}
	})
	run("先开升配单、续费、再付升配单", func(t *testing.T, si int64) {
		old, _ := s.mustUpgradeOrder(si, midServer)
		s.renew(si, 12)
		s.refused(old, code.OrderInstanceChanged)
		again, amt := s.mustUpgradeOrder(si, midServer)
		near(t, "重新下的升配单", amt, "3360", "1")
		s.mustPay(again)
	})
	// 别的变法
	run("先开升配单、又升了别的配置", func(t *testing.T, si int64) {
		old, _ := s.mustUpgradeOrder(si, midServer)
		up, _ := s.mustUpgradeOrder(si, map[string]any{"disk_gb": float64(500)})
		s.mustPay(up)
		s.refused(old, code.OrderInstanceChanged)
	})
	run("先开升配单、自动续费续了一期", func(t *testing.T, si int64) {
		s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
		s.Exec(`UPDATE service_instances SET expires_at = NOW() + interval '10 hours', next_billing_at = NOW() + interval '10 hours' WHERE id = $1`, si)
		old, _ := s.mustUpgradeOrder(si, midServer)
		before := s.state(si).Expires
		s.tick()
		if !s.state(si).Expires.After(before) {
			t.Fatal("前提：自动续费应已续上")
		}
		s.refused(old, code.OrderInstanceChanged)
	})
	run("先开续费单、又约了降配", func(t *testing.T, si int64) {
		up, _ := s.mustUpgradeOrder(si, midServer)
		s.mustPay(up)
		old, _ := s.mustRenewOrder(si, 1)
		s.downgrade(si, smallServer)
		s.refused(old, code.OrderInstanceChanged)
		if _, amt := s.mustRenewOrder(si, 1); amt != "70.00" {
			t.Errorf("约了降配以后续费单 %s，应为 70.00", amt)
		}
	})
	run("后台改了单价", func(t *testing.T, si int64) {
		old, _ := s.mustRenewOrder(si, 1)
		s.Exec(`UPDATE service_instances SET current_price = 99 WHERE id = $1`, si)
		s.refused(old, code.OrderInstanceChanged)
	})
	run("后台改了配置", func(t *testing.T, si int64) {
		old, _ := s.mustUpgradeOrder(si, midServer)
		s.Exec(`UPDATE service_instances SET specs = specs || '{"cpu": 4}'::jsonb WHERE id = $1`, si)
		s.refused(old, code.OrderInstanceChanged)
	})
	run("升配单付款时机器已到期", func(t *testing.T, si int64) {
		old, _ := s.mustUpgradeOrder(si, midServer)
		s.Exec(`UPDATE service_instances SET expires_at = NOW() - interval '1 minute' WHERE id = $1`, si)
		s.refused(old, code.UpgradeNeedsRenew)
	})
	run("升配单付款时机器已暂停", func(t *testing.T, si int64) {
		old, _ := s.mustUpgradeOrder(si, midServer)
		s.Exec(`UPDATE service_instances SET status = 2 WHERE id = $1`, si)
		s.refused(old, code.UpgradeNotAllowed)
	})
	run("机器已经终止", func(t *testing.T, si int64) {
		old, _ := s.mustRenewOrder(si, 1)
		s.Exec(`UPDATE service_instances SET status = 4 WHERE id = $1`, si)
		s.refused(old, code.ServiceInstanceTerminated)
	})

	// 对照：没变的、变了但和价钱无关的，照常付
	run("对照：什么都没变", func(t *testing.T, si int64) {
		oid, _ := s.mustRenewOrder(si, 12)
		s.mustPay(oid)
		oid, _ = s.mustUpgradeOrder(si, midServer)
		s.mustPay(oid)
	})
	run("对照：两张续费单都付", func(t *testing.T, si int64) {
		before := s.state(si).Expires
		a, _ := s.mustRenewOrder(si, 1)
		b, _ := s.mustRenewOrder(si, 3)
		s.mustPay(a)
		s.mustPay(b)
		if got := s.state(si).Expires; !got.Equal(before.AddDate(0, 4, 0)) {
			t.Errorf("到期日 %v → %v，应多四个月", before, got)
		}
	})
	run("对照：到期后才付续费单", func(t *testing.T, si int64) {
		oid, _ := s.mustRenewOrder(si, 1)
		s.Exec(`UPDATE service_instances SET status = 3, expires_at = NOW() - interval '1 day' WHERE id = $1`, si)
		s.mustPay(oid)
		if st := s.state(si).Status; st != 1 {
			t.Errorf("续上以后 status=%d", st)
		}
	})
	run("对照：渠道自己回写了配额", func(t *testing.T, si int64) {
		up, _ := s.mustUpgradeOrder(si, midServer)
		s.Exec(`UPDATE service_instances SET specs = specs || '{"snapshot_limit": 3, "_node": "n1"}'::jsonb WHERE id = $1`, si)
		s.mustPay(up)
	})
	run("对照：改名、开自动续费", func(t *testing.T, si int64) {
		oid, _ := s.mustRenewOrder(si, 1)
		s.Exec(`UPDATE service_instances SET name = 'x', auto_renew = true, extra = COALESCE(extra, '{}'::jsonb) || '{"note": 1}'::jsonb WHERE id = $1`, si)
		s.mustPay(oid)
	})
}

// 同一台机器上刚付的另一张单还没办到机器上：先别收，办完再说。
func TestStaleOrder_OtherStillProcessing(t *testing.T) {
	s := newShop(t, "busy")
	si := s.buy(s.server("10"), smallServer, 1)
	ren, _ := s.mustRenewOrder(si, 12)
	ren2, _ := s.mustRenewOrder(si, 1)
	up, _ := s.mustUpgradeOrder(si, midServer)
	// 升配单付了钱、还没轮到开通
	s.Exec(`UPDATE orders SET status = 1, paid_at = NOW(), paid_amount = payable_amount WHERE id = $1`, up)
	s.refused(ren, code.OrderInstanceBusy)
	// 卡了很久的是出了故障，不能一直挡着客户续费
	s.Exec(`UPDATE orders SET paid_at = NOW() - interval '1 hour' WHERE id = $1`, up)
	s.mustPay(ren)
	// 续费单之间不互相挡
	s.Exec(`UPDATE orders SET paid_at = NOW(), extra = COALESCE(extra, '{}'::jsonb) - 'provisioned_at' WHERE id = $1`, ren)
	s.mustPay(ren2)
	// 续费单没办完时，升配单先别收
	up2, _ := s.mustUpgradeOrder(si, midServer)
	s.refused(up2, code.OrderInstanceBusy)
}

// 两张互相影响的单同时付，只能成一张。
func TestStaleOrder_PaidTogether(t *testing.T) {
	s := newShop(t, "race")
	pid := s.server("10")
	for i := 0; i < 8; i++ {
		si := s.buy(pid, smallServer, 1)
		ren, _ := s.mustRenewOrder(si, 12)
		up, _ := s.mustUpgradeOrder(si, midServer)
		var wg sync.WaitGroup
		rcs := make([]int, 2)
		for k, oid := range []int64{ren, up} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				rcs[k] = s.pay(oid)
			}()
		}
		wg.Wait()
		if (rcs[0] == code.OrderSuccess) == (rcs[1] == code.OrderSuccess) {
			t.Fatalf("第 %d 轮：续费单 code=%d，升配单 code=%d，应正好成一张", i, rcs[0], rcs[1])
		}
	}
}

// 前一张已经认领、机器还没改完的那一小会儿，后一张也不能付；机器改完就能付（不等上游）。
func TestStaleOrder_ClaimedNotApplied(t *testing.T) {
	s := newShop(t, "claimed")
	pid := s.server("10")
	si := s.buy(pid, smallServer, 1)
	first, _ := s.mustUpgradeOrder(si, midServer)
	second, _ := s.mustUpgradeOrder(si, map[string]any{"cpu": float64(32)})
	s.Exec(`UPDATE orders SET status = 1, paid_at = NOW(), extra = COALESCE(extra, '{}') || jsonb_build_object('provisioned_at', NOW()::text, 'provisioning', true) WHERE id = $1`, first)
	s.refused(second, code.OrderInstanceBusy)

	// 办完的单不留「正在办」；真的走一遍付款、开通
	si = s.buy(pid, smallServer, 1)
	oid, _ := s.mustUpgradeOrder(si, midServer)
	s.mustPay(oid)
	if x := s.text(`SELECT extra::text FROM orders WHERE id = $1`, oid); strings.Contains(x, "provisioning") || !strings.Contains(x, "provisioned_at") {
		t.Errorf("办完以后 extra=%s", x)
	}
	next, _ := s.mustRenewOrder(si, 1)
	s.mustPay(next)
	// 升级以前认领的单没有「正在办」：不挡
	s.Exec(`UPDATE orders SET paid_at = NOW() WHERE id = $1`, oid)
	next, _ = s.mustRenewOrder(si, 1)
	s.mustPay(next)
}

// 两张升配单几毫秒内先后付：正好成一张。间隔从 0 到 30 毫秒都试。
func TestStaleOrder_TwoUpgradesTogether(t *testing.T) {
	s := newShop(t, "race2")
	pid := s.server("10")
	for i := 0; i < 30; i++ {
		si := s.buy(pid, smallServer, 1)
		a, _ := s.mustUpgradeOrder(si, midServer)
		b, _ := s.mustUpgradeOrder(si, map[string]any{"cpu": float64(32)})
		var wg sync.WaitGroup
		rcs := make([]int, 2)
		for k, oid := range []int64{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				time.Sleep(time.Duration(i*k) * time.Millisecond)
				rcs[k] = s.pay(oid)
			}()
		}
		wg.Wait()
		if (rcs[0] == code.OrderSuccess) == (rcs[1] == code.OrderSuccess) {
			t.Errorf("第 %d 轮（间隔 %d 毫秒）：code=%v，应正好成一张；机器 %s 单价 %s", i, i, rcs, s.state(si).Specs, s.state(si).Price)
		}
	}
}

// 不管从哪条路付都要核对：后台余额扣款、系统扣款、应付 0 元的单。
func TestStaleOrder_OtherPayPaths(t *testing.T) {
	s := newShop(t, "paths")
	pid := s.server("10")
	stale := func() int64 {
		si := s.buy(pid, smallServer, 1)
		old, _ := s.mustRenewOrder(si, 12)
		up, _ := s.mustUpgradeOrder(si, midServer)
		s.mustPay(up)
		return old
	}
	for _, c := range []struct {
		name string
		pay  func(oid int64) int
	}{
		{"后台用余额付", func(oid int64) int {
			_, rc := order_service.Get().AdminPayOrderByBalance(s.Ctx, s.Req(s.uid, s.tid), &order.AdminPayOrderByBalanceReq{Id: oid})
			return rc
		}},
		{"系统扣款", func(oid int64) int { return order_service.PayOrderByBalanceSystem(s.Ctx, oid, "测试") }},
		{"应付 0 元", func(oid int64) int {
			s.Exec(`UPDATE orders SET discount_amount = total_amount, payable_amount = 0 WHERE id = $1`, oid)
			return s.pay(oid)
		}},
	} {
		oid := stale()
		before := s.balance()
		if rc := c.pay(oid); rc != code.OrderInstanceChanged || s.orderStatus(oid) != 0 || s.balance() != before {
			t.Errorf("%s：code=%d 状态=%d 余额 %s→%s", c.name, rc, s.orderStatus(oid), before, s.balance())
		}
	}
	// 对照：没变的 0 元单照常办
	si := s.buy(pid, smallServer, 1)
	oid, _ := s.mustRenewOrder(si, 1)
	s.Exec(`UPDATE orders SET discount_amount = total_amount, payable_amount = 0 WHERE id = $1`, oid)
	s.mustPay(oid)
}

// 升级到这个版本之前开的单没记开单时机器的样子：按现在的情况重算，没吃亏的照付，吃亏的要重新下单。
func TestStaleOrder_OpenedBeforeUpgrade(t *testing.T) {
	s := newShop(t, "legacy")
	pid := s.server("10")
	old := func(oid int64, total string) int64 {
		s.Exec(`UPDATE order_items SET pricing_snapshot = pricing_snapshot - 'base' - 'discount' WHERE order_id = $1`, oid)
		if total != "" { // 以前的差价算法算出来的金额
			s.Exec(`UPDATE orders SET total_amount = $2::numeric, payable_amount = $2::numeric, foreign_amount = $2::numeric WHERE id = $1`, oid, total)
		}
		return oid
	}
	run := func(name string, f func(si int64)) {
		t.Run(name, func(t *testing.T) { s.on(t); f(s.buy(pid, smallServer, 1)) })
	}
	run("续费单、机器没变：照付", func(si int64) {
		oid, _ := s.mustRenewOrder(si, 3)
		s.mustPay(old(oid, ""))
	})
	run("续费单、之后升了配：重新下单", func(si int64) {
		oid, _ := s.mustRenewOrder(si, 12)
		up, _ := s.mustUpgradeOrder(si, midServer)
		s.mustPay(up)
		s.refused(old(oid, ""), code.OrderInstanceChanged)
	})
	run("升配单、只剩一期、差价没算错：照付", func(si int64) {
		oid, _ := s.mustUpgradeOrder(si, midServer)
		s.mustPay(old(oid, ""))
	})
	run("升配单、买的那个月比 30 天长：照付", func(si int64) {
		s.Exec(`UPDATE service_instances SET purchased_at = NOW(), created_at = NOW(), current_cycle_start = NOW(),
			current_cycle_end = NOW() + interval '33 days', expires_at = NOW() + interval '33 days' WHERE id = $1`, si)
		oid, amt := s.mustUpgradeOrder(si, midServer)
		near(t, "差价", amt, "300", "0.05")
		s.mustPay(old(oid, ""))
	})
	run("升配单、多期只算了一期：重新下单", func(si int64) {
		s.renew(si, 12)
		oid, _ := s.mustUpgradeOrder(si, midServer)
		s.refused(old(oid, "300.00"), code.OrderInstanceChanged)
	})
	run("升配单、之后又续了费：重新下单", func(si int64) {
		oid, _ := s.mustUpgradeOrder(si, midServer)
		old(oid, "")
		s.renew(si, 12)
		s.refused(oid, code.OrderInstanceChanged)
	})
	run("升配单、机器到期了：先续费", func(si int64) {
		oid, _ := s.mustUpgradeOrder(si, midServer)
		s.Exec(`UPDATE service_instances SET expires_at = NOW() - interval '1 minute' WHERE id = $1`, si)
		s.refused(old(oid, ""), code.UpgradeNeedsRenew)
	})
	run("升配单、机器已经比单上的贵：重新下单", func(si int64) {
		oid, _ := s.mustUpgradeOrder(si, midServer)
		s.Exec(`UPDATE service_instances SET current_price = 900 WHERE id = $1`, si)
		s.refused(old(oid, ""), code.OrderInstanceChanged)
	})
	// 以前续的多期没记折扣：按期数查折扣表
	run("以前续的十二期，升配照样按八五折补", func(si int64) {
		oid, _ := s.mustRenewOrder(si, 12)
		s.mustPay(old(oid, ""))
		_, amt := s.mustUpgradeOrder(si, midServer)
		near(s.T.(*testing.T), "差价", amt, "3360", "1")
	})
}
