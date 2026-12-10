package order

// 2.6.0.0 跟进 #27：订单列表的每一项带 offline_payment_rejected（和订单详情里的同名字段同含义、同类型：
// 对象或 null），前端订单页不用再对每张待支付订单单独查详情。客户端 GET /api/v1/orders（开放接口
// /api/open/v1/orders 是同一个 handler）、管理端 GET /api/v1/admin/orders 都带。真库测试，连不上就跳过。

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	"github.com/hertz-contrib/jwt"
)

func TestOrderListCarriesOfflineRejected(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	stamp := time.Now().UnixNano() % 1e9
	var userID, tenantID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("orl_user_%d", stamp)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, status) VALUES ($1, $2, 1) RETURNING id`,
		userID, fmt.Sprintf("orl_%d", stamp)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM payments WHERE tenant_id = $1", tenantID)
		_, _ = pool.Exec(bg, "DELETE FROM orders WHERE tenant_id = $1", tenantID)
		_, _ = pool.Exec(bg, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", userID)
	})
	newOrder := func(suffix string) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
			VALUES ($1, $2, 'new', 0, 10, 10, NOW() + interval '1 day') RETURNING id`, tenantID, fmt.Sprintf("ORL%d%s", stamp, suffix)).Scan(&id); err != nil {
			t.Fatalf("seed order: %v", err)
		}
		return id
	}
	seq := 0
	pay := func(orderID int64, method string) int64 {
		t.Helper()
		seq++
		var id int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, created_at, updated_at)
			VALUES ($1, $2, 'pay', 10, $3, 'order', $4, 0, NOW(), NOW()) RETURNING id`,
			fmt.Sprintf("ORL%d-%d", stamp, seq), tenantID, method, orderID).Scan(&id); err != nil {
			t.Fatalf("seed payment: %v", err)
		}
		return id
	}
	reject := func(paymentID int64, reason string) {
		t.Helper()
		if ok, err := order_service.ClosePendingPayment(ctx, paymentID, "[线下入款驳回："+reason+"]", reason); err != nil || !ok {
			t.Fatalf("驳回失败: %v %v", ok, err)
		}
	}

	rejected := newOrder("a") // 最近一张是被驳回的对公转账
	pRej := pay(rejected, "offline")
	reject(pRej, "银行流水里没有这笔转账")
	plain := newOrder("b")   // 没付过
	retried := newOrder("c") // 被驳回后又发起了付款：null
	reject(pay(retried, "usdt"), "金额不对")
	pay(retried, "offline")

	r := route.NewEngine(config.NewOptions(nil))
	r.GET("/api/v1/orders", func(ctx context.Context, c *app.RequestContext) {
		c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(userID)})
		c.Set("tenant_id", tenantID)
		c.Next(ctx)
	}, ListOrder)
	r.GET("/api/v1/admin/orders", AdminListOrder)

	for _, url := range []string{
		"/api/v1/orders?page=1&limit=20",
		"/api/v1/admin/orders?page=1&limit=20&tenant_id=" + strconv.FormatInt(tenantID, 10),
	} {
		body := ut.PerformRequest(r, "GET", url, nil).Result().Body()
		var resp struct {
			Code int `json:"code"`
			Data struct {
				List  []map[string]any `json:"list"`
				Count int64            `json:"count"`
			} `json:"data"`
		}
		if err := sonic.Unmarshal(body, &resp); err != nil {
			t.Fatalf("%s: 回包解析失败: %v %s", url, err, body)
		}
		if resp.Data.Count != 3 || len(resp.Data.List) != 3 {
			t.Fatalf("%s: 应有 3 张订单，得到 count=%d len=%d: %s", url, resp.Data.Count, len(resp.Data.List), body)
		}
		byID := map[int64]map[string]any{}
		for _, it := range resp.Data.List {
			id, _ := it["id"].(float64)
			byID[int64(id)] = it
			if _, ok := it["order_no"]; !ok {
				t.Fatalf("%s: 原有字段要照旧平铺: %v", url, it)
			}
			if _, ok := it["offline_payment_rejected"]; !ok {
				t.Fatalf("%s: 每一项都要有 offline_payment_rejected（没有时是 null）: %v", url, it)
			}
		}
		got, _ := byID[rejected]["offline_payment_rejected"].(map[string]any)
		if got == nil || got["reason"] != "银行流水里没有这笔转账" || got["payment_method"] != "offline" ||
			got["payment_id"] != float64(pRej) || got["payment_no"] == "" || got["rejected_at"] == "" {
			t.Errorf("%s: 被驳回的订单应带驳回信息，得到 %v", url, byID[rejected]["offline_payment_rejected"])
		}
		for _, id := range []int64{plain, retried} {
			if v := byID[id]["offline_payment_rejected"]; v != nil {
				t.Errorf("%s: 订单 %d 应为 null，得到 %v", url, id, v)
			}
		}
		// 和详情里的同名字段一模一样
		want, _ := sonic.Marshal(order_service.OfflineRejectedOf(ctx, rejected))
		gotRaw, _ := sonic.Marshal(byID[rejected]["offline_payment_rejected"])
		var a, b map[string]any
		_ = sonic.Unmarshal(want, &a)
		_ = sonic.Unmarshal(gotRaw, &b)
		if fmt.Sprint(a) != fmt.Sprint(b) {
			t.Errorf("%s: 列表里的和详情里的不一样：列表 %s，详情 %s", url, gotRaw, want)
		}
	}
}
