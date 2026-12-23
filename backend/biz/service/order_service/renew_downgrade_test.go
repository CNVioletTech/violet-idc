package order_service_test

// 约了降配以后手动续费：新的几期按降配后的价收；提前续的，已经付过钱的那段照旧用原配置，到原到期日才降。
// 和自动续费同一口径。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/pkg/code"
)

// booked 一台中配置（370 元 / 月）的机器，约了下周期降到小配置（70 元 / 月）。
func (s *shop) booked(pid int64) int64 {
	s.T.Helper()
	si := s.buy(pid, midServer, 1)
	s.downgrade(si, smallServer)
	return si
}

func TestRenewWithDowngrade(t *testing.T) {
	s := newShop(t, "pending")
	pid := s.server("10")
	run := func(name string, f func(t *testing.T, si int64)) {
		t.Run(name, func(t *testing.T) { s.on(t); f(t, s.booked(pid)) })
	}
	still := func(t *testing.T, si int64, cpu, price string) {
		t.Helper()
		if got := s.state(si); s.spec(si, "cpu") != cpu || got.Price != price {
			t.Errorf("cpu=%s 单价=%s，应为 %s 核 %s 元", s.spec(si, "cpu"), got.Price, cpu, price)
		}
	}

	run("提前续一期", func(t *testing.T, si int64) {
		first := s.state(si).Expires
		pre := s.renewPreview(si, 1)
		if amt := s.renew(si, 1); amt != "70.00" || pre.Total != amt || pre.PerCyclePrice != "70.00" {
			t.Errorf("应付 %s，预览 %s（单期 %s），应为 70.00", amt, pre.Total, pre.PerCyclePrice)
		}
		if got := s.state(si).Expires.Unix(); got != pre.NewExpiresAt {
			t.Errorf("预览的到期时间 %d，实际 %d", pre.NewExpiresAt, got)
		}
		still(t, si, "16", "370.00") // 原来那一期按 370 付过，照旧用
		s.tick()
		still(t, si, "16", "370.00")
		s.age(si, fmt.Sprintf("%d seconds", int(time.Until(first).Seconds())+5))
		s.tick()
		still(t, si, "2", "70.00") // 过了原到期日，降下来
		if st := s.state(si); st.Status != 1 || strings.Contains(st.Extra, "pending_") {
			t.Errorf("status=%d extra=%s", st.Status, st.Extra)
		}
		if _, amt := s.mustRenewOrder(si, 1); amt != "70.00" {
			t.Errorf("降下来以后续费 %s", amt)
		}
	})
	run("提前续十二期：新的十二期都按低价", func(t *testing.T, si int64) {
		if amt := s.renew(si, 12); amt != "714.00" { // 70×12×0.85
			t.Errorf("应付 %s，应为 714.00", amt)
		}
		still(t, si, "16", "370.00")
	})
	run("分两次提前续：降配时间不往后挪", func(t *testing.T, si int64) {
		s.renew(si, 1)
		s.renew(si, 1)
		s.age(si, "32 days")
		s.tick()
		still(t, si, "2", "70.00")
	})
	run("到期以后才续：当场降", func(t *testing.T, si int64) {
		s.age(si, "33 days")
		s.tick()
		if st := s.state(si).Status; st != 3 {
			t.Fatalf("前提：应已过期 status=%d", st)
		}
		if amt := s.renew(si, 1); amt != "70.00" {
			t.Errorf("应付 %s，应为 70.00", amt)
		}
		still(t, si, "2", "70.00")
	})
	run("对照：没约降配的按现价续", func(t *testing.T, _ int64) {
		si := s.buy(pid, midServer, 1)
		if amt := s.renew(si, 1); amt != "370.00" {
			t.Errorf("应付 %s", amt)
		}
		still(t, si, "16", "370.00")
	})

	// 提前续过费以后又要升配：到原到期日之前从 370 补起，之后那几期是按 70 付的、从 70 补起
	run("续过低价以后又升配", func(t *testing.T, si int64) {
		s.renew(si, 12)
		bigger := map[string]any{"cpu": float64(26)} // 470 元 / 月
		pre, _ := s.preview(si, bigger)
		oid, amt := s.mustUpgradeOrder(si, bigger)
		near(t, "差价", amt, "4180", "1") // 100×1 + 400×12×0.85
		near(t, "预览的差价", pre, amt, "0.02")
		s.mustPay(oid)
		s.age(si, "33 days")
		s.tick()
		still(t, si, "26", "470.00") // 升配作废了降配，到了原到期日也不降
	})
	run("续过低价以后不想降了：补回差价", func(t *testing.T, si int64) {
		s.renew(si, 1)
		oid, amt := s.mustUpgradeOrder(si, map[string]any{"cpu": float64(16)})
		near(t, "差价", amt, "300", "0.05")
		s.mustPay(oid)
		s.age(si, "33 days")
		s.tick()
		still(t, si, "16", "370.00")
	})
	run("续过低价以后又约别的降配：等这次生效", func(t *testing.T, si int64) {
		s.renew(si, 1)
		_, rc := service_instance_service.Get().DowngradeServiceInstance(s.Ctx, s.Req(s.uid, s.tid),
			&service_instance.DowngradeServiceInstanceReq{Id: si, Specs: specsOf(map[string]any{"cpu": float64(8)})})
		if rc != code.DowngradeNotAllowed {
			t.Errorf("code=%d，应为 %d", rc, code.DowngradeNotAllowed)
		}
		s.age(si, "33 days")
		s.tick()
		still(t, si, "2", "70.00")
		s.downgrade(si, map[string]any{"cpu": float64(1)}) // 生效以后又可以约了
	})
	run("对照：还没续费时可以改约", func(t *testing.T, si int64) {
		s.downgrade(si, map[string]any{"cpu": float64(8)})
		if _, amt := s.mustRenewOrder(si, 1); amt != "290.00" {
			t.Errorf("改约以后续费 %s，应为 290.00", amt)
		}
	})
}

// 降配预览：按合并后的整份规格算；生效时间是到期日，手动续过费的也对。
func TestDowngradePreview(t *testing.T) {
	s := newShop(t, "dgprev")
	si := s.buy(s.server("10"), midServer, 1)
	s.renew(si, 3)
	r, rc := pricing_service.Get().DowngradePreview(s.Ctx, s.Req(s.uid, s.tid), &pricing.DowngradePreviewReq{ServiceInstanceId: si, NewSpecs: specsOf(map[string]any{"cpu": float64(8)})})
	if rc != code.PricingSuccess || r.NextCyclePrice != "290.00" || r.CurrentCyclePrice != "370.00" {
		t.Errorf("code=%d 下周期 %s 现在 %s，应为 290.00 / 370.00", rc, r.NextCyclePrice, r.CurrentCyclePrice)
	}
	if want := s.state(si).Expires.Unix(); r.EffectiveAt != want {
		t.Errorf("生效时间 %d，应为到期日 %d", r.EffectiveAt, want)
	}
	s.downgrade(si, map[string]any{"cpu": float64(8)})
	if _, amt := s.mustRenewOrder(si, 1); amt != r.NextCyclePrice {
		t.Errorf("降配后续费 %s，和预览 %s 不一样", amt, r.NextCyclePrice)
	}
}
