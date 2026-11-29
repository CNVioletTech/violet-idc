package notify_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

func TestRenderSinglePass(t *testing.T) {
	got := Render("你好 {tenant_name}：{content}", map[string]string{
		"tenant_name": "甲",
		"content":     "余额 {balance} 元",
		"balance":     "1",
	})
	if got != "你好 甲：余额 {balance} 元" {
		t.Fatalf("变量值里的占位符不应被二次替换: %q", got)
	}
	if Render("无占位", nil) != "无占位" {
		t.Fatal("无变量应原样返回")
	}
}

func TestHTMLVarsEscape(t *testing.T) {
	v := htmlVars(map[string]string{"name": "<b>x</b>\ny"})
	if v["name"] != "&lt;b&gt;x&lt;/b&gt;<br>y" {
		t.Fatalf("unexpected: %q", v["name"])
	}
}

// 目录里声明的每个变量都得有示例值，否则「测试发送」发出去的邮件带着裸占位符。
func TestSampleVarsCoverCatalog(t *testing.T) {
	_, evs := Catalog()
	for _, e := range evs {
		s := SampleVars(e.Key)
		for _, v := range e.Vars {
			if _, ok := s[v.Name]; !ok {
				t.Errorf("event %s var %s 缺示例值", e.Key, v.Name)
			}
		}
	}
}

// 种子必须都指向目录里的事件，否则 EnsureDefaults 会静默跳过。
func TestSeedsKnown(t *testing.T) {
	for _, s := range seeds {
		if !IsKnownEvent(s.Event) {
			t.Errorf("seed %s 不在事件目录里", s.Event)
		}
	}
}

// 测试发送要能说出"这次用的是插件默认模板码"：读的是短信插件配置里的 default_template_code。
func TestSMSDefaultTemplateCode(t *testing.T) {
	old := globals.PluginManager
	defer func() { globals.PluginManager = old }()

	globals.PluginManager = nil
	if got := smsDefaultTemplateCode(); got != "" {
		t.Fatalf("没有插件管理器时应为空: %q", got)
	}
	store := &memStore{states: map[string]plugin.State{
		"sms": {Name: "sms", Enabled: true, Config: map[string]string{"default_template_code": " SMS_100 "}},
	}}
	m, err := plugin.NewManager(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = m
	if got := smsDefaultTemplateCode(); got != "SMS_100" {
		t.Fatalf("应读出插件默认模板码: %q", got)
	}
}
