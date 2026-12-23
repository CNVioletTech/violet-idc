package order_service_test

// 有显示条件的规格（换线路出不同的带宽档之类）、没有规格模板的计价项：
// 落进订单快照、写到机器上、发给上游的规格，必须和计价用的是同一份——机器拿到的都收了钱。

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/specrule"

	"github.com/bytedance/sonic"
	"github.com/shopspring/decimal"
)

// chain 三级条件：a 要 b=1 才出现，b 要 c=1 才出现。基础价 10，a 每单位 100，别的不要钱。
func (s *shop) chain(pid int64) int64 {
	s.SelectSpec(pid, "c", "0", "1")
	s.SelectSpec(pid, "b", "1", "2")
	s.SelectSpec(pid, "a", "5", "9")
	s.when(pid, "b", `{"c":"1"}`)
	s.when(pid, "a", `{"b":"1"}`)
	s.priceItem(s.planOf(pid), "a", "per_unit", "100")
	return pid
}

// worth 机器上现在这份规格，按 chain 的价目该收多少（不看显示条件：机器上有就得收）。
func (s *shop) worth(specs string) string {
	s.T.Helper()
	var m map[string]any
	if err := sonic.UnmarshalString(specs, &m); err != nil {
		s.T.Fatal(err)
	}
	return money.Format(money.Parse(specrule.Str(m["a"])).Mul(decimal.NewFromInt(100)).Add(decimal.NewFromInt(10)))
}

func TestHiddenSpecs_Purchase(t *testing.T) {
	s := newShop(t, "when")
	pid := s.chain(s.reseller("10"))
	for _, c := range []struct {
		specs map[string]any
		want  string
		on    string
	}{
		{map[string]any{"c": "0", "b": "1", "a": "9"}, "10.00", `{"c":"0"}`}, // 隐藏的父项、子项一起交
		{map[string]any{"c": "0", "a": "9"}, "10.00", `{"c":"0"}`},
		{map[string]any{"b": "1", "a": "9"}, "10.00", `{"c":"0"}`}, // 最上面那层没交：按默认的 c=0 算
		{map[string]any{"c": "0.0", "b": "1.0", "a": "9"}, "10.00", `{"c":"0"}`},
		{map[string]any{"c": "1", "b": "2", "a": "9"}, "10.00", `{"c":"1","b":"2"}`},
		// 对照：真选中的照收、照给，父项换什么写法都一样
		{map[string]any{"c": "1", "b": "1", "a": "9"}, "910.00", `{"c":"1","b":"1","a":"9"}`},
		{map[string]any{"c": "1.0", "b": "1", "a": "9"}, "910.00", `{"c":"1","b":"1","a":"9"}`},
		{map[string]any{"c": " 1 ", "b": "1e0", "a": "9"}, "910.00", `{"c":"1","b":"1","a":"9"}`},
		{map[string]any{"c": "1", "b": " 1.0", "a": "5"}, "510.00", `{"c":"1","b":"1","a":"5"}`},
	} {
		t.Run(fmt.Sprint(c.specs), func(t *testing.T) {
			s := s.on(t)
			resellReset()
			q, rc := pricing_service.Get().CalculatePrice(s.Ctx, s.Req(s.uid, s.tid), &pricing.CalculatePriceReq{ProductId: pid, Specs: specsOf(c.specs), BillingType: 1, BillingCycle: p32(1)})
			if rc != code.PricingSuccess || q.FinalPrice != c.want {
				t.Errorf("试算 code=%d %s，应为 %s", rc, q.GetFinalPrice(), c.want)
			}
			oid, amt, rc := s.order(pid, c.specs, 1)
			if rc != code.OrderSuccess || amt != c.want {
				t.Fatalf("下单 code=%d 应付 %s，应为 %s", rc, amt, c.want)
			}
			s.mustPay(oid)
			si := s.ID(`SELECT service_instance_id FROM order_items WHERE order_id = $1`, oid)
			s.ready(si)
			sameJSON(t, "快照", s.text(`SELECT specs_snapshot::text FROM order_items WHERE order_id = $1`, oid), c.on)
			sameJSON(t, "机器", s.state(si).Specs, c.on)
			sameJSON(t, "发给上游", resellSpecs(), c.on)
			if w := s.worth(s.state(si).Specs); w != amt {
				t.Errorf("机器上的规格该收 %s，实收 %s", w, amt)
			}
		})
	}
}

func TestHiddenSpecs_Cart(t *testing.T) {
	s := newShop(t, "whencart")
	pid := s.chain(s.Product("manual", nil, "10"))
	for _, c := range []struct {
		specs map[string]any
		want  string
		on    string
	}{
		{map[string]any{"c": "0", "b": "1", "a": "9"}, "10.00", `{"c":"0"}`},
		{map[string]any{"c": "1.0", "b": "1", "a": "9"}, "910.00", `{"c":"1","b":"1","a":"9"}`},
	} {
		r := s.Req(s.uid, s.tid)
		if rc := cart_service.Get().Add(s.Ctx, r, &cart_service.AddReq{ProductId: pid, Quantity: 1, BillingType: 1, BillingCycle: 1, Specs: c.specs}); rc != code.CartSuccess {
			t.Fatalf("加购 code=%d", rc)
		}
		list, rc := cart_service.Get().List(s.Ctx, r)
		if rc != code.CartSuccess {
			t.Fatalf("列表 code=%d", rc)
		}
		if l := list["list"].([]cart_service.CartLine); len(l) != 1 || l[0].Amount != c.want {
			t.Errorf("%v：购物车列表 %+v，应为 %s", c.specs, l, c.want)
		}
		if _, rc := cart_service.Get().Checkout(s.Ctx, r, &cart_service.CheckoutReq{}); rc != code.CartSuccess {
			t.Fatalf("结算 code=%d", rc)
		}
		oid := s.ID(`SELECT id FROM orders WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, s.tid)
		if amt := s.text(`SELECT payable_amount::numeric(20,2)::text FROM orders WHERE id = $1`, oid); amt != c.want {
			t.Errorf("%v：结算应付 %s，应为 %s", c.specs, amt, c.want)
		}
		sameJSON(t, "快照", s.text(`SELECT specs_snapshot::text FROM order_items WHERE order_id = $1`, oid), c.on)
	}
}

func TestHiddenSpecs_Change(t *testing.T) {
	s := newShop(t, "whenup")
	pid := s.chain(s.reseller("10"))
	low := map[string]any{"c": "0"}
	full := map[string]any{"c": "1", "b": "1", "a": "9"}
	buy := func(m map[string]any) int64 {
		si := s.buy(pid, m, 1)
		s.ready(si)
		resellCalls(1)
		resellReset()
		return si
	}

	t.Run("只交隐藏的那几项：没有改动，不受理", func(t *testing.T) {
		s := s.on(t)
		si := buy(low)
		if _, _, rc := s.upgradeOrder(si, map[string]any{"b": "1", "a": "9"}); rc == code.Success {
			t.Errorf("升配被受理了")
		}
		sameJSON(t, "机器", s.state(si).Specs, `{"c":"0"}`)
	})
	t.Run("隐藏的跟着别的改动一起交：不给也不收", func(t *testing.T) {
		s := s.on(t)
		si := buy(low)
		// c=1、b=2 时 a 不出现
		oid, amt, rc := s.upgradeOrder(si, map[string]any{"c": "1.0", "b": "2", "a": "9"})
		if rc != code.Success || oid != 0 {
			t.Fatalf("code=%d 订单=%d 应付 %s", rc, oid, amt)
		}
		sameJSON(t, "机器", s.state(si).Specs, `{"c":"1","b":"2"}`)
		if w := s.worth(s.state(si).Specs); w != s.state(si).Price {
			t.Errorf("机器值 %s，单价 %s", w, s.state(si).Price)
		}
	})
	t.Run("对照：真选中的照收照给", func(t *testing.T) {
		s := s.on(t)
		si := buy(low)
		oid, amt := s.mustUpgradeOrder(si, full)
		near(t, "差价", amt, "900", "0.1")
		if p, _ := s.preview(si, full); p == "" {
			t.Errorf("预览没有差价")
		}
		s.mustPay(oid)
		resellCalls(1)
		sameJSON(t, "机器", s.state(si).Specs, `{"c":"1","b":"1","a":"9"}`)
		sameJSON(t, "发给上游", resellSpecs(), `{"c":"1","b":"1","a":"9"}`)
		if s.state(si).Price != "910.00" {
			t.Errorf("单价 %s", s.state(si).Price)
		}
	})
	t.Run("降配把父项关掉：到期后名下的规格一起去掉", func(t *testing.T) {
		s := s.on(t)
		si := buy(full)
		s.downgrade(si, low)
		if p := s.pending(si); p != "10.00" {
			t.Errorf("下周期价 %s", p)
		}
		s.renew(si, 1)
		s.age(si, "32 days")
		s.tick()
		resellCalls(2)
		sameJSON(t, "机器", s.state(si).Specs, `{"c":"0"}`)
		sameJSON(t, "发给上游", resellSpecs(), `{"c":"0"}`)
		if st := s.state(si); s.worth(st.Specs) != st.Price {
			t.Errorf("机器 %s 单价 %s", st.Specs, st.Price)
		}
	})
}

// 换线路：两条线路各有自己的带宽档。旧线路的带宽要从机器上去掉，新线路的没交要补，不能「换了线路、带宽没收钱」。
func TestHiddenSpecs_SwitchLine(t *testing.T) {
	s := newShop(t, "whenline")
	pid := s.reseller("10")
	s.SelectSpec(pid, "line", "1", "2")
	s.SelectSpec(pid, "bw", "5", "10")
	s.SelectSpec(pid, "bw_l2", "20", "50")
	s.when(pid, "bw", `{"line":"1"}`)
	s.when(pid, "bw_l2", `{"line":"2"}`)
	s.priceItem(s.planOf(pid), "bw", "per_unit", "10")
	s.priceItem(s.planOf(pid), "bw_l2", "per_unit", "10")
	for _, c := range []struct {
		specs       map[string]any
		price, on   string
		diffAtStart string
	}{
		{map[string]any{"line": "2", "bw_l2": "50"}, "510.00", `{"line":"2","bw_l2":"50"}`, "450"},
		{map[string]any{"line": "2"}, "210.00", `{"line":"2","bw_l2":"20"}`, "150"}, // 新线路的带宽没交：按第一档补、照收
		{map[string]any{"line": "1", "bw": "10", "bw_l2": "50"}, "110.00", `{"line":"1","bw":"10"}`, "50"},
	} {
		si := s.buy(pid, map[string]any{"line": "1", "bw": "5"}, 1) // 60
		s.ready(si)
		oid, amt := s.mustUpgradeOrder(si, c.specs)
		near(t, fmt.Sprint(c.specs, " 差价"), amt, c.diffAtStart, "0.1")
		resellCalls(1)
		resellReset()
		s.mustPay(oid)
		resellCalls(1)
		if p := s.state(si).Price; p != c.price {
			t.Errorf("%v：单价 %s，应为 %s", c.specs, p, c.price)
		}
		sameJSON(t, "机器", s.state(si).Specs, c.on)
		sameJSON(t, "发给上游", resellSpecs(), c.on)
	}
}

// 老机器买的时候还没有 region 这一项，站长后来加了它、又让带宽跟着它走：机器上的带宽照算、不能丢。
func TestHiddenSpecs_OldMachineWithoutParent(t *testing.T) {
	s := newShop(t, "whenold")
	pid := s.Product("manual", nil, "10")
	s.SelectSpec(pid, "bw", "5", "10")
	s.SelectSpec(pid, "disk", "1", "2")
	s.priceItem(s.planOf(pid), "bw", "per_unit", "10")
	s.priceItem(s.planOf(pid), "disk", "per_unit", "10")
	si := s.buy(pid, map[string]any{"bw": "10", "disk": "1"}, 1) // 120
	s.SelectSpec(pid, "region", "a", "b")
	s.when(pid, "bw", `{"region":"b"}`)
	oid, amt := s.mustUpgradeOrder(si, map[string]any{"disk": "2"})
	near(t, "差价", amt, "10", "0.1")
	s.mustPay(oid)
	sameJSON(t, "机器", s.state(si).Specs, `{"bw":"10","disk":"2"}`)
	if p := s.state(si).Price; p != "130.00" {
		t.Errorf("单价 %s", p)
	}
}

// 随便交：各种写法、各种残缺的组合，只要成交，机器上有的都收了钱（按机器上的规格反过来算，等于单价）。
func TestHiddenSpecs_NothingForFree(t *testing.T) {
	s := newShop(t, "whenany")
	pid := s.chain(s.Product("manual", nil, "10"))
	rnd := rand.New(rand.NewPCG(124, 1))
	vals := map[string][]any{
		"c": {"0", "1", float64(1), "1.0", " 1 ", "1e0", "01", "+1", "0.0", "", nil, true, "x"},
		"b": {"1", "2", float64(1), "1.00", " 1", "1e0", "", nil, "9"},
		"a": {"5", "9", float64(9), "9.0", " 9 ", "9e0", "0.9e1", "", nil, "-9", "900"},
	}
	pick := func() map[string]any {
		m := map[string]any{}
		for _, k := range []string{"a", "b", "c"} {
			if rnd.IntN(4) > 0 {
				m[k] = vals[k][rnd.IntN(len(vals[k]))]
			}
		}
		return m
	}
	check := func(si int64, did string, m map[string]any) {
		t.Helper()
		if st := s.state(si); s.worth(st.Specs) != st.Price {
			t.Errorf("%s %#v：机器 %s 该收 %s，单价 %s", did, m, st.Specs, s.worth(st.Specs), st.Price)
		}
	}
	bought, changed := 0, 0
	for i := 0; i < 40; i++ {
		m := pick()
		oid, amt, rc := s.order(pid, m, 1)
		if rc != code.OrderSuccess {
			continue
		}
		bought++
		s.mustPay(oid)
		si := s.ID(`SELECT service_instance_id FROM order_items WHERE order_id = $1`, oid)
		if w := s.worth(s.state(si).Specs); w != amt {
			t.Errorf("新购 %#v：机器 %s 该收 %s，实收 %s", m, s.state(si).Specs, w, amt)
		}
		for j := 0; j < 2; j++ {
			m = pick()
			if oid, _, rc := s.upgradeOrder(si, m); rc == code.Success {
				changed++
				if oid > 0 {
					s.mustPay(oid)
				}
				check(si, "升配", m)
			} else if s.tryDowngrade(si, m) == code.Success {
				changed++
				s.age(si, "33 days")
				s.renew(si, 1) // 到期以后才续：当场降
				check(si, "降配", m)
			}
		}
	}
	if bought < 10 || changed < 10 {
		t.Errorf("成交太少，没测到东西：新购 %d、变配 %d", bought, changed)
	}
}

// 机器上早就有显示条件不满足的收费规格。以前换线路时留下来的，从来没收过钱：下次变配时去掉；
// 买完以后站长才加的条件，客户一直在付钱：留着，升降配只按这次改的算。
func TestHiddenSpecs_Leftovers(t *testing.T) {
	s := newShop(t, "whenstale")
	mk := func() int64 {
		pid := s.Product("manual", nil, "10")
		s.SelectSpec(pid, "line", "1", "2")
		s.SelectSpec(pid, "bw", "5", "10")
		s.SelectSpec(pid, "disk", "1", "2", "9")
		s.priceItem(s.planOf(pid), "bw", "per_unit", "10")
		s.priceItem(s.planOf(pid), "disk", "per_unit", "10")
		return pid
	}
	t.Run("没收过钱的：去掉", func(t *testing.T) {
		s := s.on(t)
		pid := mk()
		s.when(pid, "bw", `{"line":"1"}`)
		si := s.buy(pid, map[string]any{"line": "2", "disk": "1"}, 1) // 20
		s.Exec(`UPDATE service_instances SET specs = specs || '{"bw":"10"}' WHERE id = $1`, si)
		oid, amt := s.mustUpgradeOrder(si, map[string]any{"disk": "2"})
		near(t, "差价", amt, "10", "0.05")
		s.mustPay(oid)
		sameJSON(t, "机器", s.state(si).Specs, `{"line":"2","disk":"2"}`)
		if p := s.state(si).Price; p != "30.00" {
			t.Errorf("单价 %s", p)
		}
	})
	t.Run("一直在付钱的：留着", func(t *testing.T) {
		s := s.on(t)
		pid := mk()
		si := s.buy(pid, map[string]any{"line": "2", "bw": "10", "disk": "2"}, 1) // 130
		s.when(pid, "bw", `{"line":"1"}`)
		oid, amt := s.mustUpgradeOrder(si, map[string]any{"disk": "9"})
		near(t, "差价", amt, "70", "0.05")
		s.mustPay(oid)
		sameJSON(t, "机器", s.state(si).Specs, `{"line":"2","bw":"10","disk":"9"}`)
		if p := s.state(si).Price; p != "200.00" {
			t.Errorf("单价 %s", p)
		}
		s.downgrade(si, map[string]any{"disk": "1"})
		if p := s.pending(si); p != "120.00" {
			t.Errorf("降配后的价 %s", p)
		}
	})
}

// 一直在付带宽的钱，站长后来给带宽加了显示条件、又调了价：不算带宽的目录价碰巧等于现价，也不能把带宽去掉。
func TestHiddenSpecs_PaidButPriceCoincides(t *testing.T) {
	s := newShop(t, "whenpaid")
	for _, c := range []struct {
		name   string
		before bool // 条件是买之前就有的（下单那一刻就没收带宽的钱）
		specs  string
		price  string
	}{
		{"条件是买完以后加的：留着", false, `{"line":"2","bw":"10","disk":"9"}`, "550.00"}, // 130 + 60×7
		{"对照：买之前就有的：去掉", true, `{"line":"2","disk":"9"}`, "550.00"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := s.on(t)
			pid := s.Product("manual", nil, "10")
			s.SelectSpec(pid, "line", "1", "2")
			s.SelectSpec(pid, "bw", "5", "10")
			s.SelectSpec(pid, "disk", "1", "2", "9")
			s.priceItem(s.planOf(pid), "bw", "per_unit", "10")
			s.priceItem(s.planOf(pid), "disk", "per_unit", "10")
			disk := func(price int) {
				s.Exec(`UPDATE pricing_items SET unit_price = $2 WHERE plan_id = $1 AND spec_code = 'disk'`, s.planOf(pid), price)
			}
			if c.before {
				s.when(pid, "bw", `{"line":"1"}`)
				disk(60)
			}
			si := s.buy(pid, map[string]any{"line": "2", "bw": "10", "disk": "2"}, 1)
			if p := s.state(si).Price; p != "130.00" {
				t.Fatalf("前提：单价 %s", p)
			}
			if c.before {
				s.Exec(`UPDATE service_instances SET specs = specs || '{"bw":"10"}' WHERE id = $1`, si)
			} else {
				s.when(pid, "bw", `{"line":"1"}`)
				disk(60)
			}
			oid, amt := s.mustUpgradeOrder(si, map[string]any{"disk": "9"})
			near(t, "差价", amt, "420", "0.1")
			s.mustPay(oid)
			sameJSON(t, "机器", s.state(si).Specs, c.specs)
			if p := s.state(si).Price; p != c.price {
				t.Errorf("单价 %s", p)
			}
		})
	}
}

// 计价项没有对应的规格模板：选购页上没得选，没交的按最少的数量收，不能当 0 元。
func TestPricingItemWithoutTemplate(t *testing.T) {
	s := newShop(t, "notpl")
	pid := s.Product("manual", nil, "5")
	plan := s.planOf(pid)
	s.priceItem(plan, "cpu", "per_unit", "10")
	s.priceItem(plan, "memory_gb", "per_unit", "5")
	s.Exec(`UPDATE pricing_items SET min_quantity = 2 WHERE plan_id = $1 AND spec_code = 'memory_gb'`, plan)
	for _, c := range []struct {
		name  string
		specs map[string]any
		want  string
	}{
		{"什么都不带", map[string]any{}, "25.00"},                   // 5 + 10×1 + 5×2
		{"只带 cpu", map[string]any{"cpu": float64(4)}, "55.00"}, // 5 + 40 + 5×2
		{"对照：带全了的照交的算", map[string]any{"cpu": float64(4), "memory_gb": float64(8)}, "85.00"},
	} {
		oid, amt, rc := s.order(pid, c.specs, 1)
		if rc != code.OrderSuccess || amt != c.want {
			t.Errorf("%s：code=%d 应付 %s，应为 %s", c.name, rc, amt, c.want)
			continue
		}
		if s.snapshot(oid, "cpu") == "" || s.snapshot(oid, "memory_gb") == "" {
			t.Errorf("%s：快照里没有补上的数量", c.name)
		}
	}
	t.Run("对照：这些不替客户补", func(t *testing.T) {
		s := s.on(t)
		pid := s.server("10")
		plan := s.planOf(pid)
		s.priceItem(plan, "cpu_hours", "per_unit", "3") // 按用量出账
		s.priceItem(plan, "free_line", "fixed", "0")    // 不要钱
		s.priceItem(plan, "extra_ip", "per_unit", "30") // 站长停用了的规格
		s.SelectSpec(pid, "extra_ip", "1")
		s.Exec(`UPDATE spec_templates SET status = 0 WHERE product_id = $1 AND code = 'extra_ip'`, pid)
		s.priceItem(plan, "addon", "per_unit", "30") // 最少 0 份
		s.Exec(`UPDATE pricing_items SET min_quantity = 0 WHERE plan_id = $1 AND spec_code = 'addon'`, plan)
		_, amt, rc := s.order(pid, smallServer, 1)
		if rc != code.OrderSuccess || amt != "70.00" {
			t.Errorf("code=%d 应付 %s，应为 70.00", rc, amt)
		}
	})
	t.Run("对照：老机器不补", func(t *testing.T) {
		s := s.on(t)
		pid := s.server("10")
		si := s.buy(pid, smallServer, 1)
		s.priceItem(s.planOf(pid), "backup", "per_unit", "30") // 买完以后站长才加的
		_, amt := s.mustUpgradeOrder(si, midServer)
		near(t, "升配差价", amt, "300", "0.1")
	})
}
