package payment_service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5"
)

// chargedPay 假的外部支付插件：建单时自报"网关按 chargedCur 收 chargedAmt"。
type chargedPay struct{ name, chargedAmt, chargedCur string }

func (p *chargedPay) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypePayment, Title: "test charged"}
}
func (p *chargedPay) ExternalPlugin() bool { return true }
func (p *chargedPay) CreatePayment(_ context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	return &plugin.PaymentResult{PayURL: "https://pay.test/" + req.OutTradeNo, ChargedAmount: p.chargedAmt, ChargedCurrency: p.chargedCur}, nil
}
func (p *chargedPay) VerifyCallback(context.Context, plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("unused")
}
func (p *chargedPay) Refund(context.Context, plugin.RefundRequest) (string, error) {
	return "", errors.New("unused")
}
func (p *chargedPay) Query(context.Context, string) (*plugin.PaymentQueryResult, error) {
	return nil, errors.New("unused")
}

// 充值时插件自报的网关实收必须核对（2026-09-10 审计 #4）：回调按支付单上记的
// foreign_amount 核金额，插件说"按 USD 收 0.01"、不校验就写进去，付 0.01 美元整笔充值到账。
func TestRecharge_PluginChargedAmountIsVerified(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	withSiteDomain(t, "idc.example.com") // 回调地址按本站域名拼；测试渠道是外部插件，拼不出会拒绝下单
	// t.Cleanup 在 defer 之后跑：连接池要留到下面注册的清理都做完再关
	t.Cleanup(globals.Close)
	ctx := context.Background()
	pool := globals.DB.Pool
	if globals.PluginManager == nil {
		if err := globals.InitPluginManager(ctx); err != nil {
			t.Skipf("skip: init plugin manager failed: %v", err)
		}
	}
	if !currency.IsBase("CNY") {
		t.Skipf("skip: 本用例按本位币 CNY 写，当前本位币 %s", currency.Base())
	}

	// USD 汇率 7.2：充值 200 CNY，网关按 USD 收应是 27.78
	var insertedCur bool
	if err := pool.QueryRow(ctx, `INSERT INTO currencies (code, name, symbol, decimals, enabled, sort, created_at, updated_at)
		VALUES ('USD', '美元', '$', 2, true, 99, NOW(), NOW()) ON CONFLICT (code) DO NOTHING RETURNING true`).Scan(&insertedCur); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("seed currency: %v", err)
	}
	var rateID int64
	if err := pool.QueryRow(ctx, `INSERT INTO exchange_rates (code, rate, effective_at) VALUES ('USD', 7.2, NOW() - interval '1 hour') RETURNING id`).Scan(&rateID); err != nil {
		t.Fatalf("seed rate: %v", err)
	}
	currency.Invalidate()
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM exchange_rates WHERE id = $1`, rateID)
		if insertedCur {
			_, _ = pool.Exec(ctx, `DELETE FROM currencies WHERE code = 'USD'`)
		}
		currency.Invalidate()
	}()

	var userID, tenantID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("rcg_charged_%d", time.Now().UnixNano())).Scan(&userID); err != nil {
		t.Skipf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, 'rcg charged', 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, userID).Scan(&tenantID); err != nil {
		t.Skipf("seed tenant: %v", err)
	}
	defer func() {
		for _, q := range []string{
			`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id = $1)`,
			`DELETE FROM transaction_records WHERE tenant_id = $1`,
			`DELETE FROM payments WHERE tenant_id = $1`,
			`DELETE FROM asset_accounts WHERE tenant_id = $1`,
			`DELETE FROM tenants WHERE id = $1`,
		} {
			_, _ = pool.Exec(ctx, q, tenantID)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	}()
	balance := func() string {
		var b string
		_ = pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0)::text FROM asset_accounts WHERE tenant_id = $1`, tenantID).Scan(&b)
		return b
	}

	recharge := func(name, chargedAmt, chargedCur string) (string, int) {
		p := &chargedPay{name: name, chargedAmt: chargedAmt, chargedCur: chargedCur}
		if !plugin.Replace(p) {
			t.Fatalf("register fake plugin %s failed", name)
		}
		t.Cleanup(func() {
			plugin.Unregister(name)
			_, _ = pool.Exec(context.Background(), `DELETE FROM plugins WHERE name = $1`, name)
		})
		if err := globals.PluginManager.SetEnabled(ctx, name, true); err != nil {
			t.Fatalf("enable %s: %v", name, err)
		}
		c := app.NewContext(1)
		c.Set("tenant_id", tenantID)
		resp, rc := asset_service.Get().Recharge(ctx, c, &asset.RechargeReq{Amount: "200", PayMethod: name})
		return resp.GetPaymentNo(), rc
	}

	// 1. 插件少报：200 CNY 只报 0.01 USD —— 必须在建单时就拒绝
	if no, rc := recharge("t_rcg_under", "0.01", "USD"); rc == code.RechargeSuccess {
		ok := handleGatewayPaid(ctx, "t_rcg_under", no, "T-UNDER", "0.01")
		t.Fatalf("插件报 0.01 USD，200 元充值仍建单成功；随后回调按 0.01 USD 核对结果=%v，余额=%s", ok, balance())
	}
	if money.Cmp(balance(), "0") != 0 {
		t.Fatalf("少报的充值不该入账，余额=%s", balance())
	}

	// 2. 插件如实报：27.78 USD（在汇率浮动范围内）—— 照常建单，回调按 27.78 核对后入账 200
	no, rc := recharge("t_rcg_honest", "27.78", "USD")
	if rc != code.RechargeSuccess {
		t.Fatalf("如实报价的充值应建单成功，got code=%d", rc)
	}
	var cur, foreign string
	_ = pool.QueryRow(ctx, `SELECT currency, foreign_amount::numeric::text FROM payments WHERE payment_no = $1`, no).Scan(&cur, &foreign)
	if cur != "USD" || money.Cmp(foreign, "27.78") != 0 {
		t.Fatalf("支付单应记网关实收 USD 27.78，got %s %s", cur, foreign)
	}
	if !handleGatewayPaid(ctx, "t_rcg_honest", no, "T-HONEST", "27.78") {
		t.Fatal("如实报价的回调应入账")
	}
	if money.Cmp(balance(), "200") != 0 {
		t.Fatalf("入账后余额应为 200，got %s", balance())
	}
}
