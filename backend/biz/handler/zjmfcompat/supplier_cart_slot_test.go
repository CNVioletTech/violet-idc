package zjmfcompat

// 占位的边角：前面的断了会让出来、迟到的步骤拿不到别人的购物车、结算没成还能再来。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func shortCart(t *testing.T, wait, hold time.Duration) {
	t.Helper()
	w, h := cartWait, cartHold
	cartWait, cartHold = wait, hold
	t.Cleanup(func() { cartWait, cartHold = w, h })
}

func (b *cartBuyer) mustStart(t *testing.T, who string) {
	t.Helper()
	if r := b.clear(); r.Status != 200 {
		t.Fatalf("%s 清购物车: %s", who, r)
	}
	if r := b.add(); r.Status != 200 {
		t.Fatalf("%s 加购物车: %s", who, r)
	}
}

// 第一单加完购物车就断了：还占着的时候第二单等不到、明确失败；过期以后第二单能下，配置是自己的。
// 断掉的那单这时再来结算，拿不到第二单的东西，从头重来就能下。
func TestSupplyCart_AbandonedOrderGivesWay(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			shortCart(t, 200*time.Millisecond, 1500*time.Millisecond)
			s := newSupplier(t, fmt.Sprintf("gone%d", i))
			money := s.wallet()
			tok := s.token()
			a := s.buyer(face, tok, 701, "100.00", "配置甲")
			b := s.buyer(face, tok, 702, "250.00", "配置乙").on(anotherReplica())
			a.mustStart(t, "A")
			if r := b.clear(); r.HTTP != 200 || r.Status != 400 || !strings.Contains(r.Msg, "请稍后重试") {
				t.Errorf("A 还占着，B 应明确失败: %s", r)
			}
			time.Sleep(1500 * time.Millisecond)
			b.mustStart(t, "B（A 过期以后）")
			if r := a.settle(); r.Status != 400 {
				t.Errorf("A 迟到的结算不该成功: %s", r)
			}
			if r := b.settle(); r.Status != 200 {
				t.Fatalf("B 结算: %s", r)
			}
			if r := b.pay(); r.Status != face.paid {
				t.Fatalf("B 付款: %s", r)
			}
			b.check(t, "B", "250")
			if step, r := a.buy(); step != "" {
				t.Fatalf("A 从头重来，%s: %s", step, r)
			}
			a.check(t, "A", "100")
			if got := money(); got != "650 / 2 / 2" {
				t.Errorf("余额 / 订单 / 已付 = %s，应为 650 / 2 / 2", got)
			}
		})
	}
}

// A 迟到的加购落进了 B 的购物车：B 的加购要被拒绝（不能带着 A 的配置去结算），B 重来一遍就好。
func TestSupplyCart_LateAddNeverMixesIn(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			s := newSupplier(t, fmt.Sprintf("late%d", i))
			money := s.wallet()
			tok := s.token()
			a := s.buyer(face, tok, 801, "100.00", "配置甲")
			b := s.buyer(face, tok, 802, "250.00", "配置乙")
			if r := b.clear(); r.Status != 200 {
				t.Fatalf("B 清购物车: %s", r)
			}
			a.add() // 迟到的，成不成都行
			if r := b.add(); r.Status != 400 {
				t.Errorf("购物车里已经是别人的商品，B 的加购应失败: %s", r)
			}
			if r := a.settle(); r.Status != 400 {
				t.Errorf("A 不能用 B 占的位置结算: %s", r)
			}
			if step, r := b.buy(); step != "" {
				t.Fatalf("B 重来，%s: %s", step, r)
			}
			b.check(t, "B", "250")
			// 反过来：B 先加好了，A 迟到的加购不能把它盖掉
			c := s.buyer(face, tok, 803, "50.00", "配置丙")
			c.mustStart(t, "C")
			if r := a.add(); r.Status != 400 {
				t.Errorf("A 迟到的加购应失败: %s", r)
			}
			if r := c.settle(); r.Status != 200 {
				t.Fatalf("C 结算: %s", r)
			}
			if r := c.pay(); r.Status != face.paid {
				t.Fatalf("C 付款: %s", r)
			}
			c.check(t, "C", "50")
			if got := money(); got != "700 / 2 / 2" {
				t.Errorf("余额 / 订单 / 已付 = %s，应为 700 / 2 / 2", got)
			}
		})
	}
}

// 不报主机编号的结算拿不走报了编号的那台的购物车，反过来也一样；不同下游系统的编号相同也不算同一台。
func TestSupplyCart_SettleChecksHost(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			s := newSupplier(t, fmt.Sprintf("who%d", i))
			money := s.wallet()
			a := s.buyer(face, s.token(), 901, "100.00", "配置甲")
			a.mustStart(t, "A")
			mine := a.id
			for name, id := range map[string]map[string]string{
				"没报主机":     {},
				"另一台":      {"downstream_token": mine["downstream_token"], face.hostField: "902"},
				"别家系统的同编号": {"downstream_token": "another", face.hostField: "901"},
			} {
				a.id = id
				if r := a.settle(); r.Status != 400 || !strings.Contains(r.Msg, "不是这台主机") {
					t.Errorf("%s 结算应被拒绝: %s", name, r)
				}
			}
			a.id = mine
			if r := a.settle(); r.Status != 200 {
				t.Fatalf("A 自己结算: %s", r)
			}
			if r := a.settle(); r.Status != 400 {
				t.Errorf("同一个购物车不能结算两次: %s", r)
			}
			if r := a.pay(); r.Status != face.paid {
				t.Fatalf("A 付款: %s", r)
			}
			a.check(t, "A", "100")
			if got := money(); got != "900 / 1 / 1" {
				t.Errorf("余额 / 订单 / 已付 = %s", got)
			}
		})
	}
}

// 正在结算时同一台主机又来（上一次请求超时了）：要等结算出结果，不能另开一单；
// 结算没成的，购物车还在，直接再结算一次也行。
func TestSupplyCart_RetryDuringSettle(t *testing.T) {
	shortCart(t, 200*time.Millisecond, 30*time.Second)
	face := cartFaces[0]
	s := newSupplier(t, "settling")
	money := s.wallet()
	a := s.buyer(face, s.token(), 951, "100.00", "配置甲")
	a.mustStart(t, "A")
	key := s.f.ID(`SELECT id FROM api_keys WHERE key_id = $1`, s.KeyID)
	who := map[string]any{"downstream_token": a.id["downstream_token"], "downstream_host_id": "951"}
	slot, _, err := takeCart(s.f.Ctx, key, who, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := a.clear(); r.Status != 400 {
		t.Errorf("上一次还在结算，同一台重来应等着: %s", r)
	}
	if r := a.settle(); r.Status != 400 {
		t.Errorf("同一个购物车不能同时结算两次: %s", r)
	}
	putBackCart(s.f.Ctx, key, slot.N)
	if r := a.settle(); r.Status != 200 {
		t.Fatalf("上次没成，再结算一次: %s", r)
	}
	if r := a.pay(); r.Status != face.paid {
		t.Fatalf("付款: %s", r)
	}
	a.check(t, "A", "100")
	if got := money(); got != "900 / 1 / 1" {
		t.Errorf("余额 / 订单 / 已付 = %s", got)
	}
}

// 老财务加购回了购物车位置，结算带回来就按它核对；写死 0 的下游照旧。
func TestSupplyCart_FinancePosition(t *testing.T) {
	s := newSupplier(t, "pos")
	face := cartFaces[1]
	a := s.buyer(face, s.token(), 961, "100.00", "配置甲")
	if r := a.clear(); r.Status != 200 {
		t.Fatalf("清购物车: %s", r)
	}
	r := a.add()
	pos := num(r.Data, "i")
	if r.Status != 200 || pos <= 0 {
		t.Fatalf("加购应回位置 data.i: %s", r)
	}
	with := func(p string) supplierResp {
		f := map[string]string{"pos[0]": p}
		for k, v := range a.id {
			f[k] = v
		}
		return s.call("POST", face.settle, a.tok, f)
	}
	if r := with("12345"); r.Status != 400 {
		t.Errorf("位置对不上应拒绝: %s", r)
	}
	if r := with(fmt.Sprint(pos)); r.Status != 200 {
		t.Errorf("位置对得上应成功: %s", r)
	}
	b := s.buyer(face, a.tok, 962, "100.00", "配置乙")
	b.mustStart(t, "B")
	a = b
	if r := with("0"); r.Status != 200 {
		t.Errorf("写死 0 的下游应照旧: %s", r)
	}
}

// 一口气来十几台：一台一台走完，配置、价格、扣款都对得上。
func TestSupplyCart_Burst(t *testing.T) {
	const n = 12
	s := newSupplier(t, "burst")
	money := s.wallet()
	tok := s.token()
	replica := anotherReplica()
	type result struct {
		b    *cartBuyer
		step string
		r    supplierResp
	}
	buyers := make([]*cartBuyer, n)
	for i := range buyers {
		buyers[i] = s.buyer(cartFaces[i%2], tok, 1000+i, fmt.Sprintf("%d.00", 10+i), fmt.Sprintf("配置%d", i))
		if i%3 == 0 {
			buyers[i].on(replica)
		}
	}
	done := make(chan result, n)
	for _, b := range buyers {
		go func() {
			step, r := b.buy()
			done <- result{b, step, r}
		}()
	}
	for range buyers {
		if x := <-done; x.step != "" {
			t.Errorf("%s %s: %s", x.b.spec, x.step, x.r)
		}
	}
	for i, b := range buyers {
		b.check(t, b.spec, fmt.Sprint(10+i))
	}
	if got, want := money(), fmt.Sprintf("%d / %d / %d", 1000-(10*n+n*(n-1)/2), n, n); got != want {
		t.Errorf("余额 / 订单 / 已付 = %s，应为 %s", got, want)
	}
	if globals.CacheClient == nil {
		t.Fatal("测试环境没有缓存")
	}
}
