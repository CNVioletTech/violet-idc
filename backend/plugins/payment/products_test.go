package payment

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// usePluginConfig 测试里把某个插件的配置放进进程内的管理器（不碰库）。
func usePluginConfig(t *testing.T, name string, cfg map[string]string) {
	t.Helper()
	prevPM, prevCfg := globals.PluginManager, globals.Cfg
	pm, err := plugin.NewManager(context.Background(), memStore{name: {Name: name, Enabled: true, Config: cfg}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	if globals.Cfg == nil {
		globals.Cfg = &config.Config{}
	}
	t.Cleanup(func() { globals.PluginManager, globals.Cfg = prevPM, prevCfg })
}

// schemaDefault 插件表单里某个字段的默认值（后台没保存过时控制台按它显示开关）。
func schemaDefault(t *testing.T, m plugin.Manifest, key string) string {
	t.Helper()
	for _, f := range m.ConfigSchema {
		if f.Key == key {
			if f.Type != plugin.FieldSwitch {
				t.Fatalf("%s 应是开关，得到 %s", key, f.Type)
			}
			return f.Default
		}
	}
	t.Fatalf("表单里没有 %s", key)
	return ""
}

// 需求表 #4 约束：老站升级后默认值与现在一致——支付宝只用电脑网站支付。
// 老站的插件配置里根本没有产品开关这几个键，任何设备都应挑到 page。
func TestAlipayProducts_UpgradeKeepsPagePay(t *testing.T) {
	m := alipayPlugin{}.Manifest()
	if schemaDefault(t, m, "product_page") != "1" {
		t.Fatal("电脑网站支付默认应勾选")
	}
	for _, d := range alipayProducts {
		if d.key != alipayPage && schemaDefault(t, m, d.cfgKey) != "0" {
			t.Errorf("%s 默认不该勾选", d.title)
		}
	}
	usePluginConfig(t, "alipay", map[string]string{"app_id": "2021000000000001"}) // 升级前保存的配置：没有任何产品键
	for _, scene := range []string{plugin.ScenePC, plugin.SceneMobile, plugin.SceneWechat, plugin.SceneAlipay} {
		plan, err := alipayPlugin{}.PlanPayment(context.Background(), plugin.PaymentRequest{Scene: scene})
		if err != nil {
			t.Fatalf("%s: %v", scene, err)
		}
		if plan.Product != alipayPage || !plan.Legacy || plan.AuthURL != "" {
			t.Errorf("%s: 升级后应照旧走电脑网站支付，得到 %+v", scene, plan)
		}
	}
}

// 一个都没勾：说清楚原因，不要静默退回某个产品（站长可能正是因为没签约才取消的）。
func TestProducts_NoneTicked(t *testing.T) {
	usePluginConfig(t, "alipay", map[string]string{"product_page": "0"})
	_, err := alipayPlugin{}.PlanPayment(context.Background(), plugin.PaymentRequest{Scene: plugin.ScenePC})
	if err == nil || !strings.Contains(err.Error(), "一个支付产品都没有勾选") {
		t.Fatalf("应报没勾选产品，得到 %v", err)
	}
	if p, hint := (alipayPlugin{}).ProductFor(plugin.ScenePC); p != "" || hint == "" {
		t.Fatalf("结账页应标成不可用并给原因：%q %q", p, hint)
	}
}
