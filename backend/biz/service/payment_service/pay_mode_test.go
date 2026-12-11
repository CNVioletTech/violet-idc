package payment_service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

// shapePay 假支付插件：建单结果按给定形状返回（模拟微信 Native / 支付宝跳转 / 线下）。
type shapePay struct {
	name string
	res  plugin.PaymentResult
}

func (p *shapePay) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypePayment, Title: "test shape"}
}
func (p *shapePay) ExternalPlugin() bool { return true }
func (p *shapePay) CreatePayment(context.Context, plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	r := p.res
	return &r, nil
}
func (p *shapePay) VerifyCallback(context.Context, plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("unused")
}
func (p *shapePay) Refund(context.Context, plugin.RefundRequest) (string, error) {
	return "", errors.New("unused")
}
func (p *shapePay) Query(context.Context, string) (*plugin.PaymentQueryResult, error) {
	return nil, errors.New("unused")
}

type memPluginStore map[string]plugin.State

func (m memPluginStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m memPluginStore) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// 需求表 #1「微信支付电脑端不出二维码、手机拉不起微信」：充值与订单支付的应答必须带
// pay_mode / qr_content，告诉前端微信 Native 要画二维码而不是跳 pay_url（weixin:// 码串）。
// 修之前应答里没有这两个字段，前端只能拿 pay_url 整页跳转。
func TestPayResponses_CarryPayModeAndQRContent(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	withSiteDomain(t, "idc.example.com") // 回调地址按本站域名拼；测试渠道是外部插件，拼不出会拒绝下单
	ctx := context.Background()
	pool := globals.DB.Pool
	// 插件启停放在进程内：不写测试库的 plugins 表，也不把绑着本用例连接池的管理器留给后面的用例
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, memPluginStore{})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })

	const wxCode = "weixin://wxpay/bizpayurl?pr=PayModeT1"
	shapes := map[string]plugin.PaymentResult{
		"t_pm_wechat": {PayURL: wxCode, QRContent: wxCode},
		"t_pm_alipay": {PayURL: "https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay", QRContent: "https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay"},
		"t_pm_usdt":   {PayURL: "TAddr01", QRContent: "TAddr01", Instructions: "转 USDT", Manual: true},
	}
	for name, res := range shapes {
		if !plugin.Replace(&shapePay{name: name, res: res}) {
			t.Fatalf("register fake plugin %s failed", name)
		}
		name := name
		t.Cleanup(func() { plugin.Unregister(name) })
		if err := globals.PluginManager.SetEnabled(ctx, name, true); err != nil {
			t.Fatalf("enable %s: %v", name, err)
		}
	}

	var userID, tenantID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("pay_mode_%d", time.Now().UnixNano())).Scan(&userID); err != nil {
		t.Skipf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, 'pay mode', 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, userID).Scan(&tenantID); err != nil {
		t.Skipf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM payments WHERE tenant_id = $1`,
			`DELETE FROM orders WHERE tenant_id = $1`,
			`DELETE FROM asset_accounts WHERE tenant_id = $1`,
			`DELETE FROM tenants WHERE id = $1`,
		} {
			_, _ = pool.Exec(context.Background(), q, tenantID)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	// 应答按 utils.Ok 的方式序列化，前端看到的就是这些键
	asJSON := func(v any) map[string]any {
		b, err := sonic.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		if err := sonic.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	check := func(where string, m map[string]any, wantMode, wantQR string) {
		t.Helper()
		if m["pay_mode"] != wantMode || m["qr_content"] != wantQR {
			t.Errorf("%s: pay_mode=%v qr_content=%v，应为 %q / %q（pay_url=%v）", where, m["pay_mode"], m["qr_content"], wantMode, wantQR, m["pay_url"])
		}
	}

	// 1. 充值
	recharge := func(method string) map[string]any {
		c := app.NewContext(1)
		c.Set("tenant_id", tenantID)
		resp, rc := asset_service.Get().Recharge(ctx, c, &asset.RechargeReq{Amount: "100", PayMethod: method})
		if rc != code.RechargeSuccess {
			t.Fatalf("充值 %s 建单失败 code=%d", method, rc)
		}
		return asJSON(resp)
	}
	m := recharge("t_pm_wechat")
	check("充值·微信", m, "qrcode", wxCode)
	if m["pay_url"] != wxCode {
		t.Errorf("充值·微信 pay_url 应保持 code_url 以兼容老前端，得到 %v", m["pay_url"])
	}
	check("充值·支付宝", recharge("t_pm_alipay"), "redirect", "")
	check("充值·USDT", recharge("t_pm_usdt"), "manual", "TAddr01")

	// 2. 订单支付
	payOrder := func(method string) map[string]any {
		var orderID int64
		if err := pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
			VALUES ($1, $2, 'new', 0, 88, 88, NOW() + interval '1 day') RETURNING id`,
			tenantID, fmt.Sprintf("PMODE%d", time.Now().UnixNano())).Scan(&orderID); err != nil {
			t.Fatalf("seed order: %v", err)
		}
		c := app.NewContext(1)
		c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(userID)})
		c.Set("tenant_id", tenantID)
		resp, rc := order_service.Get().PayOrder(ctx, c, &order.PayOrderReq{Id: orderID, PayMethod: method})
		if rc != code.OrderSuccess {
			t.Fatalf("订单支付 %s 失败 code=%d", method, rc)
		}
		return asJSON(resp)
	}
	m = payOrder("t_pm_wechat")
	check("订单·微信", m, "qrcode", wxCode)
	if m["payment_no"] == "" {
		t.Errorf("订单·微信 应带 payment_no 供前端轮询")
	}
	check("订单·支付宝", payOrder("t_pm_alipay"), "redirect", "")
	check("订单·USDT", payOrder("t_pm_usdt"), "manual", "TAddr01")
}
