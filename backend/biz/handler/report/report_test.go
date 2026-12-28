package report

// 需要真实数据库（APP_DATABASE_URL），连不上就跳过。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func TestMain(m *testing.M) {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			_ = os.Chdir(dir)
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	os.Exit(m.Run())
}

// 从老系统迁来的充值单不算订单收入：之后用这笔余额买东西的那张单才算，两张都算就重了。
func TestTrendLeavesOutImportedRechargeOrders(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx, pool := context.Background(), globals.DB.Pool
	at := time.Now().AddDate(0, 0, 1-time.Now().Day()).AddDate(0, -5, 14) // 五个月前的月中
	trend := func() (income string, orders int64) {
		t.Helper()
		c := app.NewContext(0)
		c.Request.SetRequestURI("/?months=12")
		Trend(ctx, c)
		var r struct {
			Data struct {
				List []struct {
					Month       string `json:"month"`
					OrderIncome string `json:"order_income"`
					PaidOrders  int64  `json:"paid_orders"`
				} `json:"list"`
			} `json:"data"`
		}
		if err := sonic.Unmarshal(c.Response.Body(), &r); err != nil {
			t.Fatal(err)
		}
		for _, m := range r.Data.List {
			if m.Month == at.Format("2006-01") {
				return m.OrderIncome, m.PaidOrders
			}
		}
		t.Fatalf("趋势里没有 %s：%+v", at.Format("2006-01"), r.Data.List)
		return
	}
	tag := fmt.Sprintf("rp%d", time.Now().UnixNano()%1e9)
	var uid, tid int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, tag).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, tag).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM orders WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	income, orders := trend()
	for i, o := range []struct{ typ, amount string }{{"recharge", "800"}, {"new", "600"}, {"renew", "100"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, paid_amount, paid_at, extra) VALUES ($1, $2, $3, 1, $4, $5, '{"imported": true}')`,
			tid, fmt.Sprintf("%s-%d", tag, i), o.typ, o.amount, at); err != nil {
			t.Fatal(err)
		}
	}
	after, n := trend()
	if got := money.Sub(after, income); money.Cmp(got, "700") != 0 || n-orders != 2 {
		t.Errorf("充值单不该算：订单收入应多 700、已付订单多 2，得到 %s、%d", got, n-orders)
	}
}
