package payment_service

// 网关支付回归测试的公共环境：一个客户（用户 + 租户）、进程内的插件管理器、按需种待支付订单。
// 要测试库（APP_DATABASE_URL），连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

type gwEnv struct {
	t        *testing.T
	ctx      context.Context
	pm       *plugin.Manager
	userID   int64
	tenantID int64
}

const gwHost = "idc.example.com"

func newGwEnv(t *testing.T) *gwEnv {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	pool := globals.DB.Pool
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, memPluginStore{})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })

	e := &gwEnv{t: t, ctx: ctx, pm: pm}
	e.useSiteDomain(gwHost)
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("gwenv_%d", time.Now().UnixNano())).Scan(&e.userID); err != nil {
		t.Skipf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, 'gwenv', 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, e.userID).Scan(&e.tenantID); err != nil {
		t.Skipf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id = $1)`,
			`DELETE FROM transaction_records WHERE tenant_id = $1`,
			`DELETE FROM payments WHERE tenant_id = $1`,
			`DELETE FROM orders WHERE tenant_id = $1`,
			`DELETE FROM asset_accounts WHERE tenant_id = $1`,
			`DELETE FROM tenants WHERE id = $1`,
		} {
			_, _ = pool.Exec(context.Background(), q, e.tenantID)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, e.userID)
	})
	return e
}

// reqCtx 客户的一次请求（登录态、租户、Host、UA、客户 IP）。
func (e *gwEnv) reqCtx(ua string) *app.RequestContext {
	c := app.NewContext(1)
	c.Request.SetHost(gwHost)
	c.Request.Header.SetUserAgentBytes([]byte(ua))
	c.Request.Header.Set("X-Real-IP", "203.0.113.7")
	c.Set("tenant_id", e.tenantID)
	c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(e.userID)})
	return c
}

// newOrder 一张待支付的新购订单（1 天后过期）。
func (e *gwEnv) newOrder(amount string) int64 {
	e.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
		VALUES ($1, $2, 'new', 0, $3::numeric, $3::numeric, NOW() + interval '1 day') RETURNING id`,
		e.tenantID, fmt.Sprintf("GWO%d", time.Now().UnixNano()), amount).Scan(&id); err != nil {
		e.t.Fatalf("seed order: %v", err)
	}
	return id
}

func (e *gwEnv) paymentStatus(no string) int {
	e.t.Helper()
	var st int
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT status FROM payments WHERE payment_no = $1`, no).Scan(&st); err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *gwEnv) orderStatus(id int64) int {
	e.t.Helper()
	var st int
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT status FROM orders WHERE id = $1`, id).Scan(&st); err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *gwEnv) cashBalance() string {
	var b string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(SUM(balance), 0)::numeric(20,2)::text FROM asset_accounts WHERE tenant_id = $1`, e.tenantID).Scan(&b)
	return b
}

func (e *gwEnv) countOrderPayments(orderID int64) int {
	var n int
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM payments WHERE related_type = 'order' AND related_id = $1`, orderID).Scan(&n)
	return n
}

// useSiteDomain 配置文件里的本站域名（APP_LICENSE_DOMAIN）：支付回调地址按它拼，不看请求的 Host。
// newGwEnv 默认配成 gwHost；要测「没配本站域名」的显式传空串。
func (e *gwEnv) useSiteDomain(domain string) { withSiteDomain(e.t, domain) }

// withSiteDomain 测试期间把本站域名设成 domain（globals.Init 之后调），结束还原。
// 外部支付插件（测试里的假渠道都标了 ExternalPlugin）拼不出回调地址会拒绝下单（cr-1210 pay-N2）。
func withSiteDomain(t *testing.T, domain string) {
	t.Helper()
	prev := globals.Cfg.License.Domain
	globals.Cfg.License.Domain = domain
	t.Cleanup(func() {
		if globals.Cfg != nil { // globals.Close 可能先跑
			globals.Cfg.License.Domain = prev
		}
	})
}

func strp(s string) *string { return &s }
