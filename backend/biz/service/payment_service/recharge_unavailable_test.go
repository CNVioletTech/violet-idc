package payment_service

// 充值选的支付方式现在用不了（没启用 / 没接入 / 收费插件授权不可用）：直接拒，不建待支付充值单。
//
// 2.6.3.0 复查 verify-01：recharge.go 取不到插件时并不报错，照样建一张待支付充值单、回一个打不开的
// 占位支付链接，再说「充值成功」。付订单那边早就挡了这种情况（pay_order.go），
// 充值漏了；2.6.3.0 加了收费插件的运行时授权闸门以后，「开着但授权不可用」的微信支付、USDT 也会走到这里
// （授权失效前打开、失效后才点的充值页；微信网页授权跳回来自动再提交的那一次）。
// 收尾（回调、查单补账、人工确认到账）走 PaymentPluginForSettle，不受影响，见 wechat_unlicensed_test.go（官方包）。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"
)

// licensedShapePay 收费的假支付插件（清单标了 RequiresLicense，运行时看授权）。
type licensedShapePay struct{ shapePay }

func (p *licensedShapePay) Manifest() plugin.Manifest {
	m := p.shapePay.Manifest()
	m.RequiresLicense = true
	return m
}

func TestRecharge_UnavailableMethodRejectedWithoutPendingPayment(t *testing.T) {
	e := newGwEnv(t)
	const paidName = "t_rcg_paidgw"
	if !plugin.Replace(&licensedShapePay{shapePay{name: paidName, res: plugin.PaymentResult{PayURL: "https://pay.example.com/x"}}}) {
		t.Fatalf("register fake plugin %s failed", paidName)
	}
	t.Cleanup(func() { plugin.Unregister(paidName) })
	if err := e.pm.SetEnabled(e.ctx, paidName, true); err != nil {
		t.Fatal(err)
	}
	// 授权不可用（吊销 / 断网太久 / 域名不符）：开关开着，但收费插件不生效
	license.SetStatusForTest(&license.Status{State: license.StateUnavailable, Features: []string{paidName}})
	t.Cleanup(func() { license.SetStatusForTest(nil) })
	if _, ok := globals.PaymentPluginFor(paidName); ok {
		t.Fatalf("授权不可用时 PaymentPluginFor(%s) 应取不到", paidName)
	}

	pending := func() int {
		var n int
		_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM payments WHERE tenant_id = $1 AND type = 'recharge'`, e.tenantID).Scan(&n)
		return n
	}
	for _, method := range []string{
		paidName, // 开着、但授权不可用的收费支付插件
		"bank",   // 没有这个支付插件（手工构造的请求）
	} {
		resp, rc := asset_service.Get().Recharge(e.ctx, e.reqCtx("Mozilla/5.0 (Macintosh)"), &asset.RechargeReq{Amount: "100", PayMethod: method})
		payURL := ""
		if resp != nil {
			payURL = resp.PayUrl
		}
		if rc == code.RechargeSuccess {
			t.Errorf("%s：支付方式用不了，充值却回了「充值成功」（pay_url=%q）", method, payURL)
		}
		if rc != code.UnsupportedPayMethod {
			t.Errorf("%s：应回「不支持的支付方式」(%d)，得到 %d", method, code.UnsupportedPayMethod, rc)
		}
		if n := pending(); n != 0 {
			t.Errorf("%s：支付方式用不了，却建了 %d 张待支付充值单", method, n)
		}
	}

	// 授权恢复后同一个插件照常建单（闸门不改库里的开关和配置）
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{paidName}})
	resp, rc := asset_service.Get().Recharge(e.ctx, e.reqCtx("Mozilla/5.0 (Macintosh)"), &asset.RechargeReq{Amount: "100", PayMethod: paidName})
	if rc != code.RechargeSuccess || resp.PayUrl != "https://pay.example.com/x" {
		t.Fatalf("授权恢复后应照常建单：code=%d resp=%+v", rc, resp)
	}
	if n := pending(); n != 1 {
		t.Fatalf("授权恢复后应建 1 张待支付充值单，得到 %d", n)
	}
}
