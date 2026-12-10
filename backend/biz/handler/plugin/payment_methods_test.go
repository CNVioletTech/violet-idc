package plugin

import (
	"context"
	"errors"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// listerPay 假的分产品支付插件：电脑上没有能用的产品（像只开了 JSAPI 的微信），手机上走 H5。
type listerPay struct{ name string }

func (p listerPay) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypePayment, Title: "测试微信"}
}
func (listerPay) ExternalPlugin() bool { return true }
func (listerPay) ProductFor(scene string) (string, string) {
	if scene == plugin.ScenePC {
		return "", "测试微信：已勾选的产品（JSAPI）都不能在电脑浏览器使用"
	}
	return "h5", ""
}
func (listerPay) CreatePayment(context.Context, plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	return nil, errors.New("unused")
}
func (listerPay) VerifyCallback(context.Context, plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("unused")
}
func (listerPay) Refund(context.Context, plugin.RefundRequest) (string, error) {
	return "", errors.New("unused")
}
func (listerPay) Query(context.Context, string) (*plugin.PaymentQueryResult, error) {
	return nil, errors.New("unused")
}

type memStates map[string]plugin.State

func (m memStates) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m memStates) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// 需求表 #4：结账页列支付方式时说清这台设备上用哪种产品；一种能用的都没有就标不可用并给原因，
// 不要让客户点了才报错。
func TestListPaymentMethods_ProductPerScene(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, memStates{"t_lister": {Name: "t_lister", Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })
	if !plugin.Replace(listerPay{name: "t_lister"}) {
		t.Fatal("register failed")
	}
	t.Cleanup(func() { plugin.Unregister("t_lister") })

	list := func(ua, scene string) map[string]any {
		t.Helper()
		c := app.NewContext(1)
		c.Request.Header.SetUserAgentBytes([]byte(ua))
		c.Request.SetRequestURI("/api/v1/payment-methods?scene=" + scene)
		ListPaymentMethods(ctx, c)
		var body struct {
			Data struct {
				List []map[string]any `json:"list"`
			} `json:"data"`
		}
		if err := sonic.Unmarshal(c.Response.Body(), &body); err != nil {
			t.Fatalf("%v: %s", err, c.Response.Body())
		}
		for _, m := range body.Data.List {
			if m["name"] == "t_lister" {
				return m
			}
		}
		t.Fatalf("列表里没有测试插件：%s", c.Response.Body())
		return nil
	}
	pc := list("Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0", "")
	if pc["available"] != false || pc["hint"] == "" || pc["product"] != nil {
		t.Fatalf("电脑上应不可用并给原因：%v", pc)
	}
	mobile := list("Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0", "mobile") // 前端带的 scene 优先
	if mobile["available"] != true || mobile["product"] != "h5" {
		t.Fatalf("手机上应可用、走 h5：%v", mobile)
	}
}
