package order_service_test

// 升配补多少差价：按「现在到到期日还剩几期」算；预览价 = 实收价；已到期的先续费。
// 小配置 70 元 / 月，中配置 370 元 / 月，每月差 300。

import (
	"testing"

	"Printf/backend_template/pkg/code"
)

var midServer = map[string]any{"cpu": float64(16), "memory_gb": float64(32), "disk_gb": float64(40)} // 10+160+160+40

func TestUpgradeDiff(t *testing.T) {
	s := newShop(t, "updiff")
	pid := s.server("10")
	for _, c := range []struct {
		name string
		prep func(si int64)
		buy  int32
		want string
		tol  string
	}{
		// 对照：只剩当前这一期的，和以前一样
		{"买一期当天升", nil, 1, "300", "0.05"},
		{"买一期过了一半升", func(si int64) { s.age(si, "15 days") }, 1, "150", "10"},
		{"自动续过一期再升", func(si int64) {
			s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
			s.age(si, "31 days")
			s.tick()
			s.age(si, "15 days")
		}, 1, "150", "15"},
		// 一次买多期、手动续过费的，剩下的每一期都要补
		{"一次买十二期", nil, 12, "3600", "1"},
		{"每月手动续一期，第二个月升", func(si int64) {
			s.age(si, "28 days")
			s.renew(si, 1)
			s.tick()
			s.age(si, "5 days")
			s.tick()
		}, 1, "270", "25"},
		// 多期预付打过折的，那几期按原单的折扣补
		{"买一期再续十二期（八五折）", func(si int64) { s.renew(si, 12) }, 1, "3360", "1"},                        // 300 ×（1 + 12×0.85）
		{"续三期（九五折）再续十二期", func(si int64) { s.renew(si, 3); s.renew(si, 12) }, 1, "4215", "1"},        // 300 ×（1 + 3×0.95 + 12×0.85）
		{"续十二期、用掉一年头三个月", func(si int64) { s.renew(si, 12); s.age(si, "92 days") }, 1, "2550", "30"}, // 300 × 10 × 0.85
		{"没有折扣档的期数不打折", func(si int64) { s.renew(si, 2) }, 1, "900", "1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.on(t)
			si := s.buy(pid, smallServer, c.buy)
			if c.prep != nil {
				c.prep(si)
			}
			pre, prc := s.preview(si, midServer)
			oid, amt, rc := s.upgradeOrder(si, midServer)
			if rc != code.Success || prc != code.PricingSuccess {
				t.Fatalf("升配 code=%d 预览 code=%d", rc, prc)
			}
			if oid == 0 {
				t.Fatalf("没有生成订单，一分没收就升上去了：现价 %s", s.state(si).Price)
			}
			near(t, "差价", amt, c.want, c.tol)
			near(t, "预览的差价", pre, amt, "0.02")
			s.mustPay(oid)
			if st := s.state(si); st.Price != "370.00" || s.spec(si, "cpu") != "16" {
				t.Errorf("付款后 单价 %s cpu=%s", st.Price, s.spec(si, "cpu"))
			}
		})
	}
}

// 只提交改动的那一项，预览和下单也要一致（预览以前只按提交的那几项算）。
func TestUpgradePreview_PartialSpecs(t *testing.T) {
	s := newShop(t, "partial")
	si := s.buy(s.server("10"), smallServer, 1)
	only := map[string]any{"cpu": float64(12)}
	pre, _ := s.preview(si, only)
	_, amt, rc := s.upgradeOrder(si, only)
	if rc != code.Success {
		t.Fatalf("升配 code=%d", rc)
	}
	near(t, "差价", amt, "100", "0.05")
	near(t, "预览的差价", pre, amt, "0.02")
}

// 连着升两次：第二次从第一次升完的价补起。
func TestUpgradeDiff_Twice(t *testing.T) {
	s := newShop(t, "twice")
	si := s.buy(s.server("10"), smallServer, 1)
	s.renew(si, 12)
	for _, c := range []struct {
		cpu  float64
		want string
	}{{12, "1120"}, {22, "1120"}} { // 每次每月多 100，×（1 + 12×0.85）
		oid, amt, rc := s.upgradeOrder(si, map[string]any{"cpu": c.cpu})
		if rc != code.Success {
			t.Fatalf("升到 %v 核 code=%d", c.cpu, rc)
		}
		near(t, "差价", amt, c.want, "0.5")
		s.mustPay(oid)
	}
}

// 已经到期的机器：先续费再升配，下单和预览都这么回；续完就能升。
func TestUpgrade_ExpiredNeedsRenew(t *testing.T) {
	s := newShop(t, "expired")
	pid := s.server("10")
	for _, c := range []struct {
		name string
		tick bool // 到期任务跑过没有：没跑过的状态还是运行中
	}{{"到期任务还没跑", false}, {"已经标成已过期", true}} {
		t.Run(c.name, func(t *testing.T) {
			s.on(t)
			si := s.buy(pid, smallServer, 1)
			s.age(si, "33 days")
			if c.tick {
				s.tick()
				if st := s.state(si).Status; st != 3 {
					t.Fatalf("前提：应已过期，status=%d", st)
				}
			}
			if _, rc := s.preview(si, midServer); rc != code.UpgradeNeedsRenew {
				t.Errorf("预览 code=%d，应提示先续费", rc)
			}
			if oid, amt, rc := s.upgradeOrder(si, midServer); rc != code.UpgradeNeedsRenew {
				t.Fatalf("升配 code=%d 订单=%d 应付=%q 现价=%s，应提示先续费", rc, oid, amt, s.state(si).Price)
			}
			s.renew(si, 3)
			oid, _, rc := s.upgradeOrder(si, midServer)
			if rc != code.Success || oid == 0 {
				t.Fatalf("续完费升配 code=%d 订单=%d", rc, oid)
			}
			s.mustPay(oid)
			if s.spec(si, "cpu") != "16" {
				t.Error("续完费升配没生效")
			}
		})
	}
}

// 没有到期日的（一次性付费）补一整期差价；按量付费的最多补当前这一期，过了出账点也不拦。
func TestUpgradeDiff_NotPrepaid(t *testing.T) {
	s := newShop(t, "notprepaid")
	pid := s.server("10")
	si := s.buy(pid, smallServer, 1)
	s.Exec(`UPDATE service_instances SET expires_at = NULL, current_cycle_start = NULL, current_cycle_end = NULL, billing_type = 'one_time' WHERE id = $1`, si)
	if pre, rc := s.preview(si, midServer); rc != code.PricingSuccess || pre != "300.00" {
		t.Errorf("一次性付费 差价 %s code=%d，应为 300.00", pre, rc)
	}
	si = s.buy(pid, smallServer, 3)
	s.Exec(`UPDATE service_instances SET billing_type = 'postpaid' WHERE id = $1`, si)
	if pre, rc := s.preview(si, midServer); rc != code.PricingSuccess || pre != "300.00" {
		t.Errorf("后付 差价 %s code=%d，应为 300.00", pre, rc)
	}
	s.Exec(`UPDATE service_instances SET expires_at = NOW() - interval '1 minute' WHERE id = $1`, si)
	if pre, rc := s.preview(si, midServer); rc != code.PricingSuccess || pre != "0.00" {
		t.Errorf("后付、刚过出账点 差价 %s code=%d，应为 0.00", pre, rc)
	}
}

// 续费单、升配单上的优惠券只抵那一次的钱，不影响以后补差价的折扣。
func TestUpgradeDiff_CouponNotCounted(t *testing.T) {
	s := newShop(t, "cpnratio")
	si := s.buy(s.server("10"), smallServer, 1)
	oid, _, rc := s.renewOrder(si, 3)
	if rc != code.Success {
		t.Fatalf("续费下单 code=%d", rc)
	}
	// 等同用了一张抵 100 元的券
	s.Exec(`UPDATE orders SET discount_amount = 100, payable_amount = total_amount - 100 WHERE id = $1`, oid)
	s.mustPay(oid)
	pre, _ := s.preview(si, midServer)
	near(t, "差价", pre, "1155", "1") // 300 ×（1 + 3×0.95）
}

// 迁移来的机器常常每一项都带单位（「32G」）。同样一台机器，写成纯数字还是带单位，差价和以后的单价都要一样。
func TestChangePlan_SeveralOldSpecs(t *testing.T) {
	s := newShop(t, "oldspecs")
	pid := s.server("10")
	mk := func(old map[string]string) int64 {
		si := s.buy(pid, map[string]any{"cpu": float64(4), "memory_gb": float64(32), "disk_gb": float64(500)}, 1) // 710
		for k, v := range old {
			s.Exec(`UPDATE service_instances SET specs = jsonb_set(specs, ARRAY[$2::text], to_jsonb($3::text)) WHERE id = $1`, si, k, v)
		}
		return si
	}
	for _, k := range []struct {
		name string
		old  map[string]string
	}{
		{"都是数字", nil},
		{"没改的那项是旧写法", map[string]string{"cpu": "4核"}},
		{"要改的那项是旧写法", map[string]string{"memory_gb": "32G", "disk_gb": "500G"}},
		{"每一项都是旧写法", map[string]string{"cpu": "4核", "memory_gb": "32G", "disk_gb": "500G"}},
	} {
		t.Run(k.name, func(t *testing.T) {
			s := s.on(t)
			si := mk(k.old)
			pre, _ := s.preview(si, map[string]any{"memory_gb": float64(64)})
			oid, amt, rc := s.upgradeOrder(si, map[string]any{"memory_gb": float64(64)})
			if rc != code.Success {
				t.Fatalf("升配 code=%d", rc)
			}
			near(t, "内存 32 → 64 的差价", amt, "160", "0.05")
			near(t, "预览", pre, "160", "0.05")
			s.mustPay(oid)
			if p := s.state(si).Price; p != "870.00" {
				t.Errorf("升完单价 %s，应为 870.00", p)
			}
			si = mk(k.old)
			if rc = s.tryDowngrade(si, map[string]any{"disk_gb": float64(20)}); rc != code.Success || s.pending(si) != "230.00" {
				t.Errorf("硬盘 500 → 20 以后的价 %s（code=%d），应为 230.00", s.pending(si), rc)
			}
		})
	}
	// 要改的那一项读不出原来是多少、别的项又有旧写法：算不出差多少钱，不报价，不能当成从最小数量升上来的
	t.Run("要改的那项读不出数", func(t *testing.T) {
		s := s.on(t)
		old := map[string]string{"cpu": "至强", "memory_gb": "32G"}
		if _, amt, rc := s.upgradeOrder(mk(old), map[string]any{"cpu": float64(8)}); rc == code.Success {
			t.Errorf("CPU 至强 → 8：不该报价，报了 %s", amt)
		}
		if _, amt, rc := s.upgradeOrder(mk(old), map[string]any{"memory_gb": float64(64)}); rc != code.Success {
			t.Errorf("改的是读得出数的内存，应能升：code=%d", rc)
		} else {
			near(t, "内存 32G → 64 的差价", amt, "160", "0.05")
		}
	})
}
