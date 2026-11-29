package notify_service

import (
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
