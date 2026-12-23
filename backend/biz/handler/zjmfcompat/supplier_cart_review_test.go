package zjmfcompat

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 购物车占位的几条防线（#124 反驳复核补的）。

// 甲加购被拒（商品下架），下游不会再来结算：位置要马上让出来，乙不用白等。
func TestCart_RejectedAddGivesWay(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			s := newSupplier(t, fmt.Sprintf("rvrej%d", i))
			s.wallet()
			tok := s.token()
			a := s.buyer(face, tok, 3001, "100.00", "甲")
			b := s.buyer(face, tok, 3002, "250.00", "乙")
			if r := a.clear(); r.Status != 200 {
				t.Fatal(r)
			}
			real := a.product
			a.product = 999999999 // 商品下架 / 不存在
			if r := a.add(); r.Status == 200 {
				t.Fatalf("应被拒: %s", r)
			} else {
				t.Logf("甲加购被拒: %s", r)
			}
			a.product = real
			start := time.Now()
			step, r := b.buy()
			cost := time.Since(start).Round(100 * time.Millisecond)
			t.Logf("乙：步骤=%q 用时=%s 回包=%s", step, cost, r)
			if step != "" || cost > 2*time.Second {
				t.Errorf("甲的单已经失败了，乙不该被它挡住：停在 %q，等了 %s", step, cost)
			}
		})
	}
}

// 乙已经加好了，甲迟到的加购才被拒：这时占着位的是乙，不能把乙的位放掉。
func TestCart_LateRejectedAddKeepsOthersSlot(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			s := newSupplier(t, fmt.Sprintf("rvlate%d", i))
			s.wallet()
			tok := s.token()
			a := s.buyer(face, tok, 3101, "100.00", "甲")
			b := s.buyer(face, tok, 3102, "250.00", "乙")
			key := s.f.ID(`SELECT id FROM api_keys WHERE key_id = $1`, s.KeyID)
			if r := b.clear(); r.Status != 200 {
				t.Fatal(r)
			}
			if r := b.add(); r.Status != 200 {
				t.Fatal(r)
			}
			before := readCartSlot(s.f.Ctx, globals.CacheClient, cartLockKey(key))
			a.product = 999999999
			if r := a.add(); r.Status == 200 {
				t.Fatalf("应被拒: %s", r)
			}
			after := readCartSlot(s.f.Ctx, globals.CacheClient, cartLockKey(key))
			if before == nil || after == nil || after.N != before.N {
				t.Errorf("乙的占位被甲迟到的加购放掉了: %v → %v", before, after)
			}
		})
	}
}

// 结算途中下游超时重发：等结算完，拿回原来那张单，不再占位。
func TestCart_RetryDuringSettleGetsSameOrder(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			s := newSupplier(t, fmt.Sprintf("rvdup%d", i))
			money := s.wallet()
			a := s.buyer(face, s.token(), 9001, "100.00", "甲")
			a.mustStart(t, "甲")
			key := s.f.ID(`SELECT id FROM api_keys WHERE key_id = $1`, s.KeyID)
			who := map[string]any{"downstream_token": a.id["downstream_token"], "downstream_host_id": "9001"}
			slot, _, err := takeCart(s.f.Ctx, key, who, "") // 结算进行中
			if err != nil {
				t.Fatal(err)
			}
			got := make(chan supplierResp, 1)
			go func() { got <- a.clear() }() // 下游超时重发
			time.Sleep(500 * time.Millisecond)
			oid := s.f.ID(`INSERT INTO orders (tenant_id, order_no, type, status, payable_amount, extra) VALUES ($1, $2, 'new', 0, 100,
				jsonb_build_object('zjmf', jsonb_build_object('downstream', $3::jsonb))) RETURNING id`, s.Tenant, "RVD"+s.f.Sfx+fmt.Sprint(i),
				fmt.Sprintf(`{"downstream_token":%q,"downstream_host_id":"9001"}`, a.id["downstream_token"]))
			closeCart(s.f.Ctx, key, slot.N) // 结算成功
			r := <-got
			t.Logf("重发的清购物车回 %s；原单 %d；%s", r, oid, money())
			if face.alreadyUnpaid(r) != oid {
				t.Errorf("应回原来那张未付订单 %d", oid)
			}
			if held := readCartSlot(s.f.Ctx, globals.CacheClient, cartLockKey(key)); held != nil {
				t.Errorf("回了原单以后还占着位")
			}
		})
	}
}

// 迟到的收尾不能把别人的占位放掉。
func TestCart_LateLeaveKeepsOthersSlot(t *testing.T) {
	s := newSupplier(t, "rvleave")
	key := s.f.ID(`SELECT id FROM api_keys WHERE key_id = $1`, s.KeyID)
	a, err := openCart(s.f.Ctx, key, map[string]any{"downstream_token": "t", "downstream_host_id": "1"})
	if err != nil {
		t.Fatal(err)
	}
	_ = globals.CacheClient.Del(s.f.Ctx, cartLockKey(key)) // 甲的占位过期
	b, err := openCart(s.f.Ctx, key, map[string]any{"downstream_token": "t", "downstream_host_id": "2"})
	if err != nil {
		t.Fatal(err)
	}
	putBackCart(s.f.Ctx, key, a.N)
	closeCart(s.f.Ctx, key, a.N)
	held := readCartSlot(s.f.Ctx, globals.CacheClient, cartLockKey(key))
	cur := readCartSlot(s.f.Ctx, globals.CacheClient, cartSlotKey(key))
	if held == nil || held.N != b.N || cur == nil || cur.N != b.N {
		t.Errorf("乙的占位被甲的收尾放掉了")
	}
}
