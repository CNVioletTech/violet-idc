package app

// 支付回调地址不再按请求的 Host 推导（cr-1210 pay-N2）：已启用的支付插件没填「异步回调地址」、
// 配置文件也没填本站域名（APP_LICENSE_DOMAIN）时，这个渠道下单会被拒绝。启动自检要把它念出来，
// 写清去哪填、填什么。用支付宝、易支付（两个版本都有），不连网、不要库。

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/plugin"
)

func TestPreflight_PaymentNotifyURLMissing(t *testing.T) {
	pm, err := plugin.NewManager(context.Background(), mpMemStore{
		"alipay": {Name: "alipay", Enabled: true, Config: map[string]string{"app_id": "2021000000000001"}},
		"epay":   {Name: "epay", Enabled: true, Config: map[string]string{"base_url": "https://pay.example.com", "notify_url": "https://idc.example.com/api/v1/payments/epay/notify"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}

	d := paymentNotifyIssue(cfg, pm)
	for _, want := range []string{"支付宝", "异步回调地址", "/api/v1/payments/alipay/notify", "APP_LICENSE_DOMAIN", "插件管理"} {
		if !strings.Contains(d, want) {
			t.Fatalf("自检提示应写清去哪填、填什么（缺「%s」）：%q", want, d)
		}
	}
	if strings.Contains(d, "易支付") {
		t.Fatalf("易支付填了回调地址，不该报：%q", d)
	}

	// 支付宝的回调地址写在环境变量里也算有
	cfg.Alipay.NotifyURL = "https://idc.example.com/api/v1/payments/alipay/notify"
	if d := paymentNotifyIssue(cfg, pm); d != "" {
		t.Fatalf("环境变量里有回调地址，不该报：%q", d)
	}
	cfg.Alipay.NotifyURL = ""

	// 配置文件填了本站域名：按它拼回调地址，不报
	cfg.License.Domain = "idc.example.com"
	if d := paymentNotifyIssue(cfg, pm); d != "" {
		t.Fatalf("填了 APP_LICENSE_DOMAIN 不该报：%q", d)
	}
	cfg.License.Domain = ""

	// 没启用的不报
	if err := pm.SetEnabled(context.Background(), "alipay", false); err != nil {
		t.Fatal(err)
	}
	if d := paymentNotifyIssue(cfg, pm); d != "" {
		t.Fatalf("没启用的插件不该报：%q", d)
	}
}

// extPayStub 外部支付插件（只用到清单和 ExternalPlugin 标记）。
type extPayStub struct{ plugin.PaymentPlugin }

func (extPayStub) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "t_ext_preflight", Type: plugin.TypePayment, Title: "测试外部支付"}
}
func (extPayStub) ExternalPlugin() bool { return true }

// 外部支付插件没有自己的回调地址配置项，回调地址只能按本站域名拼：已启用、又没配本站域名时也要念出来。
func TestPreflight_ExternalPaymentPluginNeedsSiteDomain(t *testing.T) {
	if !plugin.Replace(extPayStub{}) {
		t.Fatal("register stub failed")
	}
	t.Cleanup(func() { plugin.Unregister("t_ext_preflight") })
	pm, err := plugin.NewManager(context.Background(), mpMemStore{"t_ext_preflight": {Name: "t_ext_preflight", Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	d := paymentNotifyIssue(cfg, pm)
	for _, want := range []string{"测试外部支付", "/api/v1/payments/t_ext_preflight/notify", "APP_LICENSE_DOMAIN"} {
		if !strings.Contains(d, want) {
			t.Fatalf("外部支付插件没着落也要提醒（缺「%s」）：%q", want, d)
		}
	}
	cfg.License.Domain = "idc.example.com"
	if d := paymentNotifyIssue(cfg, pm); d != "" {
		t.Fatalf("填了本站域名不该报：%q", d)
	}
}

// APP_LICENSE_DOMAIN 是通配或写了多个域名：拼不出回调地址，和没配一样要提醒，并说清楚是这个值不能用。
func TestPreflight_WildcardSiteDomainTreatedAsUnset(t *testing.T) {
	pm, err := plugin.NewManager(context.Background(), mpMemStore{
		"alipay": {Name: "alipay", Enabled: true, Config: map[string]string{"app_id": "2021000000000001"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	for _, d := range []string{"*.example.com", "idc.example.com,www.example.com"} {
		cfg.License.Domain = d
		got := paymentNotifyIssue(cfg, pm)
		if !strings.Contains(got, "支付宝") || !strings.Contains(got, d) || !strings.Contains(got, "APP_LICENSE_DOMAIN") {
			t.Fatalf("APP_LICENSE_DOMAIN=%q 应当没配处理并说明这个值不能用：%q", d, got)
		}
	}
}
