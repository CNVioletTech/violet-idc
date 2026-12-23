package order_service_test

// 变配、续费的几种特殊计价：方案用外币标价、方案有续费价、老机器上有认不出的旧规格、带一次性开通费、到期日特别远。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
)

// foreign 把商品的方案改成外币标价，汇率 7。用测试专用的币种，不动别人的。
func (s *shop) foreign(pid int64) (dropRate func()) {
	s.Exec(`INSERT INTO currencies (code, name, symbol, decimals, enabled, sort) VALUES ('XTS', '测试币', 'T', 2, true, 9)
		ON CONFLICT (code) DO UPDATE SET enabled = true`)
	id := s.ID(`INSERT INTO exchange_rates (code, rate, effective_at) VALUES ('XTS', 7, NOW() - interval '1 minute') RETURNING id`)
	s.Exec(`UPDATE pricing_plans SET currency = 'XTS' WHERE product_id = $1`, pid)
	currency.Invalidate()
	drop := func() {
		_, _ = globals.DB.Pool.Exec(s.Ctx, `DELETE FROM exchange_rates WHERE id = $1`, id)
		currency.Invalidate()
	}
	s.T.Cleanup(drop)
	return drop
}

// 方案用外币标价：机器单价、差价、降配后的价、续费都按本位币算。小配置 70 → 490，中配置 370 → 2590。
func TestForeignPlan_Changes(t *testing.T) {
	s := newShop(t, "fx")
	pid := s.server("10")
	s.foreign(pid)
	run := func(name string, f func(t *testing.T, s *shop)) {
		t.Run(name, func(t *testing.T) { f(t, s.on(t)) })
	}

	run("升配", func(t *testing.T, s *shop) {
		si := s.buy(pid, smallServer, 1)
		if p := s.state(si).Price; p != "490.00" {
			t.Fatalf("前提：单价 %s", p)
		}
		pre, _ := s.preview(si, midServer)
		oid, amt := s.mustUpgradeOrder(si, midServer)
		near(t, "差价", amt, "2100", "0.5")
		near(t, "预览", pre, amt, "0.02")
		s.mustPay(oid)
		if p := s.state(si).Price; p != "2590.00" {
			t.Errorf("升配后单价 %s，应为 2590.00", p)
		}
		if _, amt := s.mustRenewOrder(si, 1); amt != "2590.00" {
			t.Errorf("升配后续费 %s", amt)
		}
	})
	run("约降配、提前续费、生效以后再续", func(t *testing.T, s *shop) {
		si := s.buy(pid, midServer, 1)
		d, rc := pricing_service.Get().DowngradePreview(s.Ctx, s.Req(s.uid, s.tid), &pricing.DowngradePreviewReq{ServiceInstanceId: si, NewSpecs: specsOf(smallServer)})
		if rc != code.PricingSuccess || d.NextCyclePrice != "490.00" {
			t.Errorf("降配预览 code=%d %s，应为 490.00", rc, d.GetNextCyclePrice())
		}
		s.downgrade(si, smallServer)
		if p := s.pending(si); p != "490.00" {
			t.Errorf("下周期价 %s", p)
		}
		if p := s.renewPreview(si, 12).Total; p != "4998.00" {
			t.Errorf("续费预览 %s", p)
		}
		if amt := s.renew(si, 12); amt != "4998.00" {
			t.Errorf("续 12 期 %s，应为 4998.00", amt)
		}
		s.age(si, "33 days")
		s.tick()
		if p := s.state(si).Price; p != "490.00" {
			t.Errorf("降下来以后单价 %s", p)
		}
		if _, amt := s.mustRenewOrder(si, 1); amt != "490.00" {
			t.Errorf("降下来以后续费 %s", amt)
		}
	})
	run("改约", func(t *testing.T, s *shop) {
		si := s.buy(pid, midServer, 1)
		s.downgrade(si, map[string]any{"cpu": float64(8)}) // 290
		s.downgrade(si, smallServer)
		if _, amt := s.mustRenewOrder(si, 1); amt != "490.00" {
			t.Errorf("改约以后续费 %s", amt)
		}
	})
	run("自动续费", func(t *testing.T, s *shop) {
		si := s.buy(pid, midServer, 1)
		s.downgrade(si, smallServer)
		s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
		s.age(si, "33 days")
		before := s.balance()
		s.tick()
		near(t, "自动续费扣款", before, s.balance(), "490")
		near(t, "自动续费扣款", s.text(`SELECT ($1::numeric - $2::numeric)::text`, before, s.balance()), "490", "0")
		if p := s.state(si).Price; p != "490.00" {
			t.Errorf("单价 %s", p)
		}
	})
	run("方案的续费价也是外币", func(t *testing.T, s *shop) {
		s.Exec(`UPDATE pricing_plans SET renewal_price = 100 WHERE product_id = $1`, pid)
		defer s.Exec(`UPDATE pricing_plans SET renewal_price = NULL WHERE product_id = $1`, pid)
		si := s.buy(pid, midServer, 1)
		if _, amt := s.mustRenewOrder(si, 1); amt != "700.00" {
			t.Errorf("续费 %s，应为 700.00", amt)
		}
		if p := s.renewPreview(si, 1).Total; p != "700.00" {
			t.Errorf("预览 %s", p)
		}
	})
	run("升级以前约好的：存的是外币数字，折算一次", func(t *testing.T, s *shop) {
		si := s.buy(pid, midServer, 1)
		s.downgrade(si, smallServer)
		s.Exec(`UPDATE service_instances SET extra = (extra - 'pending_currency') || '{"pending_price": "70.00"}' WHERE id = $1`, si)
		s.tick()
		s.tick()
		if p := s.pending(si); p != "490.00" {
			t.Errorf("下周期价 %s，应为 490.00", p)
		}
	})
	run("升级以前约好的：折算那一轮方案正好停用，留到下一轮", func(t *testing.T, s *shop) {
		si := s.buy(pid, midServer, 1)
		s.downgrade(si, smallServer)
		s.Exec(`UPDATE service_instances SET extra = (extra - 'pending_currency') || '{"pending_price": "70.00"}' WHERE id = $1`, si)
		s.Exec(`UPDATE pricing_plans SET status = 0 WHERE product_id = $1`, pid)
		s.tick()
		if ccy := s.text(`SELECT COALESCE(extra->>'pending_currency', '') FROM service_instances WHERE id = $1`, si); ccy != "" {
			t.Errorf("读不到方案，却记成了 %s %s", s.pending(si), ccy)
		}
		s.Exec(`UPDATE pricing_plans SET status = 1 WHERE product_id = $1`, pid)
		s.tick()
		if p := s.pending(si); p != "490.00" {
			t.Errorf("下周期价 %s，应为 490.00", p)
		}
	})
	run("没有汇率：算不出价，不受理", func(t *testing.T, s *shop) {
		si := s.buy(pid, midServer, 1)
		small := s.buy(pid, smallServer, 1)
		s.foreign(pid)() // 装上再撤掉，只剩外层那条
		s.Exec(`UPDATE exchange_rates SET effective_at = NOW() + interval '1 day' WHERE code = 'XTS'`)
		currency.Invalidate()
		defer func() {
			s.Exec(`UPDATE exchange_rates SET effective_at = NOW() - interval '1 minute' WHERE code = 'XTS'`)
			currency.Invalidate()
		}()
		if rc := s.tryDowngrade(si, smallServer); rc != code.ExchangeRateMissing || s.pending(si) != "" {
			t.Errorf("降配 code=%d 记下的价 %q", rc, s.pending(si))
		}
		if _, _, rc := s.upgradeOrder(small, midServer); rc != code.ExchangeRateMissing {
			t.Errorf("升配 code=%d", rc)
		}
	})
	run("对照：本位币的方案不折算", func(t *testing.T, s *shop) {
		pid := s.server("10")
		si := s.buy(pid, midServer, 1)
		s.downgrade(si, smallServer)
		s.Exec(`UPDATE service_instances SET extra = extra - 'pending_currency' WHERE id = $1`, si)
		s.tick()
		if amt := s.renew(si, 1); amt != "70.00" {
			t.Errorf("续费 %s", amt)
		}
	})
}

// 方案有续费价（首年 370、续费 600）：约一个很小的降配，续费还是 600。
func TestRenewalPriceWithDowngrade(t *testing.T) {
	s := newShop(t, "renprice")
	pid := s.server("10")
	s.Exec(`UPDATE pricing_plans SET renewal_price = 600 WHERE product_id = $1`, pid)
	si := s.buy(pid, midServer, 1)
	if _, amt := s.mustRenewOrder(si, 12); amt != "6120.00" {
		t.Fatalf("前提：没约降配续 12 期 %s", amt)
	}
	s.downgrade(si, map[string]any{"disk_gb": float64(30)}) // 少 10 元
	if p := s.renewPreview(si, 12).Total; p != "6120.00" {
		t.Errorf("预览 %s，应为 6120.00", p)
	}
	if amt := s.renew(si, 12); amt != "6120.00" {
		t.Errorf("续 12 期 %s，应为 6120.00", amt)
	}

	auto := s.buy(pid, midServer, 1)
	s.downgrade(auto, map[string]any{"disk_gb": float64(30)})
	s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, auto)
	s.age(auto, "33 days")
	before := s.balance()
	s.tick()
	near(t, "自动续费扣款", s.text(`SELECT ($1::numeric - $2::numeric)::text`, before, s.balance()), "600", "0")

	// 预览和实际续费一个价；降完以后再续也是这个价
	preview := func(si int64, specs map[string]any) *pricing.DowngradePreviewResp {
		t.Helper()
		d, rc := pricing_service.Get().DowngradePreview(s.Ctx, s.Req(s.uid, s.tid), &pricing.DowngradePreviewReq{ServiceInstanceId: si, NewSpecs: specsOf(specs)})
		if rc != code.PricingSuccess {
			t.Fatalf("降配预览 code=%d", rc)
		}
		return d
	}
	si = s.buy(pid, midServer, 1)
	if d := preview(si, smallServer); d.NextCyclePrice != "600.00" || d.CurrentCyclePrice != "370.00" {
		t.Errorf("降配预览 现在 %s 下周期 %s，应为 370.00 / 600.00", d.CurrentCyclePrice, d.NextCyclePrice)
	}
	s.downgrade(si, smallServer)
	if amt := s.renew(si, 1); amt != "600.00" {
		t.Errorf("提前续一期 %s", amt)
	}
	s.age(si, "33 days")
	s.tick()
	if amt := s.renew(si, 1); amt != "600.00" || s.state(si).Price != "70.00" {
		t.Errorf("生效以后续一期 %s，单价 %s", amt, s.state(si).Price)
	}

	// 对照：方案没有续费价的，还是按降配后的价续
	pid = s.server("10")
	si = s.buy(pid, midServer, 1)
	if d := preview(si, smallServer); d.NextCyclePrice != "70.00" {
		t.Errorf("没有续费价的方案，降配预览 %s", d.NextCyclePrice)
	}
	s.downgrade(si, smallServer)
	if amt := s.renew(si, 1); amt != "70.00" {
		t.Errorf("没有续费价的方案续费 %s", amt)
	}
}

// 约了降配、提前续过费的再升配：那几期真按降配价收的，从降配价补起；按续费价收的，和没约降配的客户补一样多。
// 中配置 370，降到 70，再升到 470；续 12 期 85 折。
func TestUpgradeDiff_PrepaidPriceSource(t *testing.T) {
	s := newShop(t, "paidby")
	pid := s.server("10")
	big := map[string]any{"disk_gb": float64(140)}
	renewalPrice := func(v any) { s.Exec(`UPDATE pricing_plans SET renewal_price = $2 WHERE product_id = $1`, pid, v) }
	noRecord := func(si int64) { // 升级以前开的续费单没记
		s.Exec(`UPDATE order_items SET pricing_snapshot = pricing_snapshot - 'price_from' WHERE service_instance_id = $1`, si)
	}
	for _, c := range []struct {
		name string
		prep func(si int64)
		want string
	}{
		{"没约降配、按续费价续 12 期", func(si int64) { renewalPrice(600); s.renew(si, 12) }, "1120"}, // 100 ×（1 + 12×0.85）
		{"约了降配、按续费价续 12 期", func(si int64) { renewalPrice(600); s.downgrade(si, smallServer); s.renew(si, 12) }, "1120"},
		{"约了降配、按降配价续 12 期", func(si int64) { s.downgrade(si, smallServer); s.renew(si, 12) }, "4180"}, // 100 + 400×12×0.85
		{"约了降配、没续", func(si int64) { renewalPrice(600); s.downgrade(si, smallServer) }, "100"},
		{"续费价正好等于降配价", func(si int64) { renewalPrice(70); s.downgrade(si, smallServer); s.renew(si, 12) }, "1120"},
		{"两样都有：1 期降配价、12 期续费价", func(si int64) {
			s.downgrade(si, smallServer)
			s.renew(si, 1)
			renewalPrice(600)
			s.renew(si, 12)
		}, "1520"}, // 100 + 400 + 100×12×0.85
		{"没记录、实付是续费价", func(si int64) { renewalPrice(600); s.downgrade(si, smallServer); s.renew(si, 12); noRecord(si) }, "1120"},
		{"没记录、实付是降配价", func(si int64) { s.downgrade(si, smallServer); s.renew(si, 12); noRecord(si) }, "4180"},
		{"没记录、实付是现价", func(si int64) { // 以前约了降配再手动续，收的还是现价
			s.downgrade(si, smallServer)
			s.renew(si, 12)
			noRecord(si)
			s.Exec(`UPDATE order_items SET unit_price = 370, amount = 3774 WHERE service_instance_id = $1 AND type = 'renew'`, si)
		}, "1120"},
		{"没记录、降配价和续费价一样，推不出来：不多收", func(si int64) { renewalPrice(70); s.downgrade(si, smallServer); s.renew(si, 12); noRecord(si) }, "1120"},
		{"自动续费按续费价扣的", func(si int64) {
			renewalPrice(600)
			s.downgrade(si, smallServer)
			s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
			s.age(si, fmt.Sprintf("%d seconds", int(time.Until(s.state(si).Expires).Seconds())-3600))
			s.tick()
		}, "100"},
		{"自动续费按降配价扣的", func(si int64) {
			s.downgrade(si, smallServer)
			s.Exec(`UPDATE service_instances SET auto_renew = true WHERE id = $1`, si)
			s.age(si, fmt.Sprintf("%d seconds", int(time.Until(s.state(si).Expires).Seconds())-3600))
			s.tick()
		}, "400"},
		{"后台送的一期：没收过降配价", func(si int64) {
			s.downgrade(si, smallServer)
			s.renew(si, 1)
			s.Exec(`UPDATE service_instances SET expires_at = expires_at + interval '1 month' WHERE id = $1`, si)
		}, "600"}, // 100 + 400 + 100
	} {
		t.Run(c.name, func(t *testing.T) {
			s := s.on(t)
			renewalPrice(nil)
			si := s.buy(pid, midServer, 1)
			c.prep(si)
			pre, _ := s.preview(si, big)
			_, amt := s.mustUpgradeOrder(si, big)
			near(t, "差价", amt, c.want, "1")
			near(t, "预览", pre, amt, "0.02")
		})
	}
}

// 老机器上有认不出的旧规格（迁移来的「2核」）：没动到它就不挡；价钱按这次改的那几项加减，降了就真的降。
func TestChange_UnreadableOldSpec(t *testing.T) {
	s := newShop(t, "oldspec")
	pid := s.server("10")
	mk := func(old string) int64 {
		si := s.buy(pid, map[string]any{"cpu": float64(2), "memory_gb": float64(32), "disk_gb": float64(500)}, 1) // 690
		s.Exec(`UPDATE service_instances SET specs = jsonb_set(specs, '{cpu}', to_jsonb($2::text)) WHERE id = $1`, si, old)
		return si
	}
	for _, old := range []string{"2核", "E5", "true"} {
		t.Run(old, func(t *testing.T) {
			s := s.on(t)
			si := mk(old)
			pre, _ := s.preview(si, map[string]any{"memory_gb": float64(64)})
			oid, amt := s.mustUpgradeOrder(si, map[string]any{"memory_gb": float64(64)})
			near(t, "只加内存的差价", amt, "160", "0.05")
			near(t, "预览", pre, amt, "0.02")
			s.mustPay(oid)
			if p := s.state(si).Price; p != "850.00" || s.spec(si, "cpu") != old {
				t.Errorf("升完单价 %s cpu=%s，应为 850.00、%s", p, s.spec(si, "cpu"), old)
			}

			si = mk(old)
			s.downgrade(si, map[string]any{"disk_gb": float64(20)})
			if p := s.pending(si); p != "210.00" {
				t.Errorf("降配后的价 %s，应为 210.00", p)
			}
			s.age(si, "33 days")
			s.tick()
			if amt := s.renew(si, 1); amt != "210.00" {
				t.Errorf("续费 %s", amt)
			}
			if st := s.state(si); st.Price != "210.00" || s.spec(si, "disk_gb") != "20" || s.spec(si, "cpu") != old {
				t.Errorf("生效以后 %s %s", st.Price, st.Specs)
			}
		})
	}
	t.Run("改的就是这一项：换成认得出的，按整份算", func(t *testing.T) {
		s := s.on(t)
		si := mk("2核")
		s.downgrade(si, map[string]any{"cpu": float64(1)})
		if p := s.pending(si); p != "680.00" {
			t.Errorf("降配后的价 %s，应为 680.00", p)
		}
	})
	// 给过特价、涨过价的：降完不低于改后规格的目录价，也不高于现价；和没有旧规格的机器一个价
	for _, c := range []struct {
		name, old, price string
		down             map[string]any
		want             string
	}{
		{"特价 490", "2核", "490", map[string]any{"disk_gb": float64(20)}, "210.00"},
		{"特价 480.01", "2核", "480.01", map[string]any{"disk_gb": float64(20)}, "210.00"},
		{"老价 440，涨价以后降硬盘", "2核", "440", map[string]any{"disk_gb": float64(80)}, "270.00"},
		{"特价 600：减差价比目录价低", "2核", "600", map[string]any{"disk_gb": float64(20)}, "210.00"},
		{"现价比目录价高：照旧减差价", "2核", "800", map[string]any{"disk_gb": float64(20)}, "320.00"},
		{"特价 100，比改后的目录价还低", "2核", "100", map[string]any{"disk_gb": float64(20)}, "210.00"},
		{"认不出是几核的，按最少的算", "E5", "490", map[string]any{"disk_gb": float64(20)}, "200.00"},
		{"数字不像这一项的，不当真", "2048MHz", "490", map[string]any{"disk_gb": float64(20)}, "200.00"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := s.on(t)
			si := mk(c.old)
			s.Exec(`UPDATE service_instances SET current_price = $2 WHERE id = $1`, si, c.price)
			s.downgrade(si, c.down)
			if p := s.pending(si); p != c.want {
				t.Errorf("降配后的价 %s，应为 %s", p, c.want)
			}
			if c.old == "2核" && c.price != "800" { // 对照：同样的机器，写法是认得出的
				same := s.buy(pid, map[string]any{"cpu": float64(2), "memory_gb": float64(32), "disk_gb": float64(500)}, 1)
				s.Exec(`UPDATE service_instances SET current_price = $2 WHERE id = $1`, same, c.price)
				s.downgrade(same, c.down)
				if p := s.pending(same); p != c.want {
					t.Errorf("没有旧规格的同样一台 %s，应为 %s", p, c.want)
				}
			}
		})
	}
	t.Run("对照：特价机器升配照旧按差价加", func(t *testing.T) {
		s := s.on(t)
		si := mk("2核")
		s.Exec(`UPDATE service_instances SET current_price = 490 WHERE id = $1`, si)
		oid, amt := s.mustUpgradeOrder(si, map[string]any{"memory_gb": float64(64)})
		near(t, "差价", amt, "160", "0.05")
		s.mustPay(oid)
		if p := s.state(si).Price; p != "650.00" {
			t.Errorf("单价 %s，应为 650.00", p)
		}
	})
	t.Run("对照：提交认不出的新值照样拒", func(t *testing.T) {
		s := s.on(t)
		si := s.buy(pid, midServer, 1)
		if rc := s.tryDowngrade(si, map[string]any{"cpu": "2核"}); rc != code.InvalidSpecs {
			t.Errorf("code=%d", rc)
		}
	})
}

// 升配多出来一项带开通费的（30 元 / 月、开通费 100）：月费按剩余期数补，开通费只收一次。
func TestUpgradeDiff_SetupFeeOnce(t *testing.T) {
	s := newShop(t, "setupfee")
	addIP := func(pid int64) {
		s.Exec(`INSERT INTO spec_templates (product_id, name, code, input_type, required, min_value, max_value, step, default_value, sort_order, status)
			VALUES ($1, 'ip_num', 'ip_num', 'slider', false, 1, 10, 1, '1', 9, 1)`, pid)
		s.priceItem(s.planOf(pid), "ip_num", "per_unit", "30")
		s.Exec(`UPDATE pricing_items SET setup_fee = 100 WHERE plan_id = $1 AND spec_code = 'ip_num'`, s.planOf(pid))
	}
	ip := func(n float64) map[string]any { return map[string]any{"ip_num": n} }
	for _, c := range []struct {
		periods int32
		want    string
	}{{1, "130"}, {12, "460"}} { // 100 + 30 × 期数
		pid := s.server("10")
		si := s.buy(pid, smallServer, c.periods)
		addIP(pid)
		pre, _ := s.preview(si, ip(1))
		oid, amt := s.mustUpgradeOrder(si, ip(1))
		near(t, fmt.Sprintf("买了 %d 期的差价", c.periods), amt, c.want, "0.1")
		near(t, "预览", pre, amt, "0.02")
		s.mustPay(oid)
		// 本来就有的，再加数量不再收开通费
		_, amt = s.mustUpgradeOrder(si, ip(2))
		near(t, "再加 1 个的差价", amt, fmt.Sprint(30*c.periods), "0.1")
	}
	// 对照：没有开通费的，和以前一样
	pid := s.server("10")
	si := s.buy(pid, smallServer, 12)
	_, amt := s.mustUpgradeOrder(si, midServer)
	near(t, "没有开通费的差价", amt, "3600", "1")
	// 外币方案的开通费也折成本位币
	pid = s.server("10")
	s.foreign(pid)
	si = s.buy(pid, smallServer, 1)
	addIP(pid)
	_, amt = s.mustUpgradeOrder(si, ip(1))
	near(t, "外币方案的差价", amt, "910", "0.5")
}

// 到期日特别远的机器：一次性、免费这类只补一期差价；到期还剩 10 年以上的不能自助升配，后台照样能改。
func TestUpgrade_FarExpiry(t *testing.T) {
	s := newShop(t, "far")
	pid := s.server("10")
	set := func(si int64, cycle, expires string) {
		s.Exec(`UPDATE service_instances SET billing_cycle = $2, expires_at = NOW() + $3::interval, current_cycle_end = NOW() + $3::interval WHERE id = $1`, si, cycle, expires)
	}
	for _, c := range []struct {
		name, cycle, expires string
		rc                   int
		want, tol            string
	}{
		{"按月、剩 70 年", "monthly", "70 years", code.UpgradeNeedsSupport, "", ""},
		{"按月、剩 11 年", "monthly", "11 years", code.UpgradeNeedsSupport, "", ""},
		{"一次性、剩 70 年", "onetime", "70 years", code.Success, "300", "0.05"},
		{"一次性（自建的写法）、剩 70 年", "one_time", "70 years", code.Success, "300", "0.05"},
		{"免费、剩 70 年", "free", "70 years", code.Success, "300", "0.05"},
		{"一次性、剩 1 年", "onetime", "1 year", code.Success, "300", "0.05"},
		{"对照：按月、剩 9 年照常补", "monthly", "9 years", code.Success, "32400", "400"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := s.on(t)
			si := s.buy(pid, smallServer, 1)
			set(si, c.cycle, c.expires)
			pre, prc := s.preview(si, midServer)
			oid, amt, rc := s.upgradeOrder(si, midServer)
			if c.rc != code.Success {
				if prc != c.rc || rc != c.rc || oid != 0 {
					t.Errorf("预览 code=%d，下单 code=%d 订单=%d，应为 %d", prc, rc, oid, c.rc)
				}
				return
			}
			if rc != code.Success {
				t.Fatalf("code=%d", rc)
			}
			near(t, "差价", amt, c.want, c.tol)
			near(t, "预览", pre, amt, "0.1")
			s.mustPay(oid)
		})
	}
	t.Run("同价换规格：没有差价，剩多久都能换", func(t *testing.T) {
		s := s.on(t)
		si := s.buy(pid, smallServer, 1)
		set(si, "monthly", "70 years")
		same := map[string]any{"cpu": float64(1), "memory_gb": float64(6)}
		if pre, rc := s.preview(si, same); rc != code.PricingSuccess || pre != "0.00" {
			t.Errorf("预览 code=%d %s", rc, pre)
		}
		if oid, _, rc := s.upgradeOrder(si, same); rc != code.Success || oid != 0 || s.spec(si, "memory_gb") != "6" || s.state(si).Price != "70.00" {
			t.Errorf("code=%d 订单=%d %+v", rc, oid, s.state(si))
		}
	})
	t.Run("对照：后台能改", func(t *testing.T) {
		s := s.on(t)
		si := s.buy(pid, smallServer, 1)
		set(si, "monthly", "70 years")
		row := repo.NewServiceInstanceRepo().FindByID(s.Ctx, si)
		if _, rc := service_instance_service.AdminChangeSpecs(s.Ctx, row, map[string]any{"cpu": float64(16)}, false, service_instance_service.TaskActor{}); rc != code.Success || s.spec(si, "cpu") != "16" {
			t.Errorf("code=%d cpu=%s", rc, s.spec(si, "cpu"))
		}
	})
}
