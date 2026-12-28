package order_service_test

// 付款、下单只用一条数据库连接：连接池里只有一条，单个请求也做得完（#124 base-04）。

import (
	"fmt"
	"testing"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/code"
)

// 升级以前开的续费单、升配单没记开单时机器的样子，付款时要在事务里重算一遍价钱。
func TestPayOldChangeOrder_OneConnection(t *testing.T) {
	s := newShop(t, "oneconn")
	pid := s.server("10")
	a, b, c := s.buy(pid, smallServer, 1), s.buy(pid, smallServer, 1), s.buy(pid, smallServer, 1)
	ren, _ := s.mustRenewOrder(a, 1)
	up, _ := s.mustUpgradeOrder(b, midServer)
	stale, _ := s.mustRenewOrder(c, 1)
	s.Exec(`UPDATE order_items SET pricing_snapshot = pricing_snapshot - 'base' WHERE order_id = ANY($1)`, []int64{ren, up, stale})
	s.Exec(`UPDATE service_instances SET current_price = 99 WHERE id = $1`, c)
	testsupport.OneConn(t)

	s.mustPay(ren)
	s.mustPay(up)
	s.refused(stale, code.OrderInstanceChanged) // 对照：价钱变了的照样不收
}

// 开放 API 下单：额度锁和写订单在同一个事务里；额度照样管用。
func TestOpenAPIOrder_OneConnection(t *testing.T) {
	s := newShop(t, "oneapi")
	pid := s.server("10")
	key := s.ID(`INSERT INTO api_keys (tenant_id, key_id, secret, name, status, daily_amount_limit) VALUES ($1, $2, $3, '供货', 1, 150) RETURNING id`,
		s.tid, "ak_one"+s.Sfx, "sk_one"+s.Sfx)
	s.Later(fmt.Sprintf(`DELETE FROM api_keys WHERE id = %d`, key))
	testsupport.OneConn(t)

	buy := func() (int64, int) {
		r, rc := again(func() (*order.CreateOrderResp, int) {
			c := s.Req(s.uid, s.tid)
			c.Set(middleware.CtxKeyApiKeyID, key)
			return order_service.Get().CreateOrder(s.Ctx, c, &order.CreateOrderReq{ProductId: pid, Specs: specsOf(smallServer), BillingType: 1, BillingCycle: p32(1), Quantity: p32(1)})
		})
		return r.GetOrderId(), rc
	}
	// 一单 70 元，一天最多 150：第三单超限
	for i, want := range []int{code.OrderSuccess, code.OrderSuccess, code.OpenApiDailyLimitExceeded} {
		oid, rc := buy()
		if rc != want {
			t.Fatalf("第 %d 单 code=%d，应为 %d", i+1, rc, want)
		}
		if rc == code.OrderSuccess {
			if got := s.text(`SELECT o.status || ' ' || (o.extra->>'api_key_id') || ' ' || COUNT(i.id) FROM orders o JOIN order_items i ON i.order_id = o.id WHERE o.id = $1 GROUP BY o.id`, oid); got != fmt.Sprintf("0 %d 1", key) {
				t.Errorf("第 %d 单落库的状态 / 密钥 / 明细数 %q", i+1, got)
			}
		}
	}
	if n := s.ID(`SELECT COUNT(*) FROM orders WHERE tenant_id = $1`, s.tid); n != 2 {
		t.Errorf("库里 %d 张单，应为 2", n)
	}
}
