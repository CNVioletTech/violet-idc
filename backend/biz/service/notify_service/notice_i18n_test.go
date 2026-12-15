package notify_service

import (
	"context"
	"encoding/json"
	"testing"

	"Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/mq"
)

// 通知是异步产生的，语言只能来自租户偏好。这里直接验文案表本身，
// 不依赖数据库——渲染逻辑对不对，看的是同一个 key 在两种语言下拿到不同文案。
func TestNoticeTextsAreLocalized(t *testing.T) {
	keys := []string{
		"notice.service_expiring.subject", "notice.service_expiring.content",
		"notice.low_balance.subject", "notice.low_balance.content",
		"notice.invoice_overdue.subject", "notice.invoice_overdue.content",
		"notice.service_suspended.subject", "notice.service_suspended.content",
		"notice.invoice_generated.subject", "notice.invoice_generated.content",
	}
	for _, k := range keys {
		zh := i18n.T("zh", k, nil)
		en := i18n.T("en", k, nil)
		if zh == k || en == k {
			t.Errorf("%s 缺文案（zh=%q en=%q）", k, zh, en)
			continue
		}
		if zh == en {
			t.Errorf("%s 中英文案相同，多半是漏翻: %q", k, zh)
		}
	}
}

// 变量必须被替换掉，不能把 {name} 这种占位符发给客户。
func TestNoticeVarsSubstituted(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{
		"tenant_id": 0, "name": "ECS-01", "days_left": 3,
	})
	n := FromBillingEvent(mq.SubjectServiceExpiring, payload)
	if n == nil {
		t.Fatal("到期事件应产出通知")
	}
	for _, s := range []string{n.Subject, n.Content} {
		if s == "" {
			t.Fatal("通知文案为空")
		}
		for _, ph := range []string{"{name}", "{days}"} {
			if contains(s, ph) {
				t.Errorf("占位符未被替换: %s 出现在 %q", ph, s)
			}
		}
	}
	if !contains(n.Subject, "ECS-01") {
		t.Errorf("实例名未出现在主题里: %q", n.Subject)
	}
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

// 「自动续费扣款失败」（#116 R4）：变量是服务名、到期时间、续费价、当前余额；默认只发站内信和邮件，短信默认关。
func TestAutoRenewFailedNotice(t *testing.T) {
	d := eventDef("service.auto_renew_failed")
	if d == nil {
		t.Fatal("事件目录里没有 service.auto_renew_failed，后台模板页 / 发送设置看不到它")
	}
	vars := map[string]bool{}
	for _, v := range d.Vars {
		vars[v.Name] = true
	}
	for _, k := range []string{"name", "expires_at", "renew_price", "balance"} {
		if !vars[k] {
			t.Errorf("变量表缺 %s", k)
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"tenant_id": 0, "service_instance_id": 9, "name": "ECS-01", "expires_at": "2026-12-15 16:55",
		"renew_price": "48.00", "balance": "1.52",
	})
	n := FromBillingEvent(mq.SubjectServiceAutoRenewFailed, payload)
	if n == nil {
		t.Fatal("自动续费扣款失败事件应产出通知")
	}
	for _, want := range []string{"ECS-01", "2026-12-15 16:55", "48.00", "1.52"} {
		if !contains(n.Subject+n.Content, want) {
			t.Errorf("通知里应有 %q：%q / %q", want, n.Subject, n.Content)
		}
	}
	for _, k := range []string{"notice.service_auto_renew_failed.subject", "notice.service_auto_renew_failed.content"} {
		if zh, en := i18n.T("zh", k, nil), i18n.T("en", k, nil); zh == k || en == k || zh == en {
			t.Errorf("%s 缺文案或漏翻（zh=%q en=%q）", k, zh, en)
		}
	}
	// 发送设置里没配过：短信关、邮件开；站长在发送设置里打开短信后照发
	if _, off := resolveOutbound(context.Background(), ChannelSMS, n, map[string]eventSetting{}, nil); !off {
		t.Error("短信默认应关闭")
	}
	if _, off := resolveOutbound(context.Background(), ChannelEmail, n, map[string]eventSetting{}, nil); off {
		t.Error("邮件默认应发送")
	}
	if _, off := resolveOutbound(context.Background(), ChannelSMS, n, map[string]eventSetting{ChannelSMS: {Enabled: true}}, nil); off {
		t.Error("发送设置里打开了短信就该发")
	}
	if DefaultEnabled("service.auto_renew_failed", ChannelSMS) || !DefaultEnabled("service.expiring", ChannelSMS) {
		t.Error("只有自动续费扣款失败的短信默认关，其它事件不变")
	}
}
