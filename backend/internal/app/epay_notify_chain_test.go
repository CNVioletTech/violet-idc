package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/internal/globals"
	hertzserver "Printf/backend_template/internal/server/hertz"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/payment"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

// memPluginStore 进程内的插件状态，不往测试库的 plugins 表里写东西。
type memPluginStore struct{ states map[string]plugin.State }

func (m *memPluginStore) LoadAll(context.Context) (map[string]plugin.State, error) {
	out := map[string]plugin.State{}
	for k, v := range m.states {
		out[k] = v
	}
	return out, nil
}

func (m *memPluginStore) Save(_ context.Context, s plugin.State) error {
	m.states[s.Name] = s
	return nil
}

// TestEpayNotify_RealChain_CreditsRecharge 需求表 #5「易支付付完不充值余额」的回归用例。
//
// 走**线上同一条**中间件链（internal/server/hertz.New 装的全部全局中间件）+ 真实路由 +
// 真实库：先用易支付充值建一张待支付单，再按彩虹易支付的方式（GET、全参数 MD5、
// http_build_query 编码，空格写成 +）发一条已支付回调，要求应答 success、余额到账。
//
// 修之前：全局 DefaultPaging 给这条 GET 补了 page=1&limit=20，插件把它们也算进签名，
// 验签必然失败，应答 fail，余额为 0。只测插件 VerifyCallback 的老用例绕开了中间件，所以一直是绿的。
func TestEpayNotify_RealChain_CreditsRecharge(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	pool := globals.DB.Pool

	const (
		pid = "10086"
		key = "epay-test-key-9f3a"
	)
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, &memPluginStore{states: map[string]plugin.State{
		"epay": {Name: "epay", Enabled: true, Config: map[string]string{
			"base_url":   "https://pay.example.invalid",
			"pid":        pid,
			"key":        key,
			"pay_type":   "alipay",
			"notify_url": "https://smart.example.invalid/api/v1/payments/epay/notify",
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })

	srv, err := hertzserver.New(globals.Cfg)
	if err != nil {
		t.Fatalf("build server: %v", err)
	}
	h := srv.Hertz()
	RegisterCommonRoutes(h)

	// 租户 + 用户（现金账户由充值按需创建）
	var userID, tenantID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("epay_chain_%d", time.Now().UnixNano())).Scan(&userID); err != nil {
		t.Skipf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, 'epay chain', 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, userID).Scan(&tenantID); err != nil {
		t.Skipf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id = $1)`,
			`DELETE FROM transaction_records WHERE tenant_id = $1`,
			`DELETE FROM payments WHERE tenant_id = $1`,
			`DELETE FROM asset_accounts WHERE tenant_id = $1`,
			`DELETE FROM tenants WHERE id = $1`,
		} {
			_, _ = pool.Exec(context.Background(), q, tenantID)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})
	balance := func() string {
		var b string
		_ = pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0)::text FROM asset_accounts WHERE tenant_id = $1`, tenantID).Scan(&b)
		return b
	}
	paymentStatus := func(no string) int16 {
		var s int16
		_ = pool.QueryRow(ctx, `SELECT status FROM payments WHERE payment_no = $1`, no).Scan(&s)
		return s
	}

	// 用真实充值流程建单：拿到的跳转地址里有 name（"账户充值 RCG…"，带空格）与 money
	recharge := func(amount string) (paymentNo string, submit url.Values) {
		c := app.NewContext(1)
		c.Set("tenant_id", tenantID)
		resp, rc := asset_service.Get().Recharge(ctx, c, &asset.RechargeReq{Amount: amount, PayMethod: "epay"})
		if rc != code.RechargeSuccess {
			t.Fatalf("epay 充值建单失败 code=%d", rc)
		}
		u, err := url.Parse(resp.GetPayUrl())
		if err != nil || !strings.HasSuffix(u.Path, "/submit.php") {
			t.Fatalf("易支付跳转地址不对: %q", resp.GetPayUrl())
		}
		return resp.GetPaymentNo(), u.Query()
	}
	// 彩虹易支付的回调：参数 + MD5 签名，http_build_query 编码
	notifyQuery := func(submit url.Values, tradeNo string) string {
		p := map[string]string{
			"pid":          pid,
			"trade_no":     tradeNo,
			"out_trade_no": submit.Get("out_trade_no"),
			"type":         submit.Get("type"),
			"name":         submit.Get("name"),
			"money":        submit.Get("money"),
			"trade_status": "TRADE_SUCCESS",
		}
		p["sign"] = payment.EpaySign(p, key)
		p["sign_type"] = "MD5"
		v := url.Values{}
		for k, x := range p {
			v.Set(k, x)
		}
		return v.Encode()
	}

	// 1. GET 回调（彩虹易支付的方式）
	no, submit := recharge("100")
	if !strings.Contains(submit.Get("name"), " ") {
		t.Fatalf("用例前提：订单标题里要带空格，才能顺带覆盖 + 号解码，name=%q", submit.Get("name"))
	}
	q := notifyQuery(submit, "EP20261204001")
	w := ut.PerformRequest(h.Engine, "GET", "/api/v1/payments/epay/notify?"+q, nil)
	if body := strings.TrimSpace(w.Body.String()); body != "success" {
		t.Fatalf("易支付 GET 回调应答 %q（应为 success），余额=%s，支付单状态=%d", body, balance(), paymentStatus(no))
	}
	if money.Cmp(balance(), "100") != 0 || paymentStatus(no) != 1 {
		t.Fatalf("回调成功后应入账 100，余额=%s 支付单状态=%d", balance(), paymentStatus(no))
	}
	// 易支付会重推：同一条再来一次，应答 success 且不重复入账
	w = ut.PerformRequest(h.Engine, "GET", "/api/v1/payments/epay/notify?"+q, nil)
	if body := strings.TrimSpace(w.Body.String()); body != "success" || money.Cmp(balance(), "100") != 0 {
		t.Fatalf("重复回调应幂等：应答=%q 余额=%s", body, balance())
	}

	// 2. POST 表单回调（部分兼容站点的方式）
	no2, submit2 := recharge("50")
	w = ut.PerformRequest(h.Engine, "POST", "/api/v1/payments/epay/notify",
		&ut.Body{Body: strings.NewReader(notifyQuery(submit2, "EP20261204002")), Len: -1},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"})
	if body := strings.TrimSpace(w.Body.String()); body != "success" {
		t.Fatalf("易支付 POST 回调应答 %q（应为 success），HTTP %d，支付单状态=%d", body, w.Code, paymentStatus(no2))
	}
	if money.Cmp(balance(), "150") != 0 {
		t.Fatalf("POST 回调后余额应为 150，得到 %s", balance())
	}

	// 3. 篡改金额的回调仍然拒绝（修复没有放松验签）
	_, submit3 := recharge("30")
	forged := notifyQuery(submit3, "EP20261204003")
	forged = strings.Replace(forged, "money=30.00", "money=3000.00", 1)
	w = ut.PerformRequest(h.Engine, "GET", "/api/v1/payments/epay/notify?"+forged, nil)
	if body := strings.TrimSpace(w.Body.String()); body != "fail" || money.Cmp(balance(), "150") != 0 {
		t.Fatalf("篡改金额的回调必须拒绝：应答=%q 余额=%s", body, balance())
	}
}
