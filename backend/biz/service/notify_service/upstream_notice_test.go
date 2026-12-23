package notify_service

import (
	"regexp"
	"testing"

	"Printf/backend_template/pkg/i18n"
)

// 上游要站长处理的三种运营提醒（#124 exec-17、exec-19）：事件目录里有、归在「运营提醒」、中英文都有、
// 出厂邮件模板用到的变量都在变量表里（后台编辑模板时看得到、也真的会传）。
func TestUpstreamOpsEvents(t *testing.T) {
	varRe := regexp.MustCompile(`\{([a-z_]+)\}`)
	for event, key := range map[string]string{
		EventUpstreamExpiresFirst:   "upstream_expires_first",
		EventUpstreamTermFailed:     "upstream_term_failed",
		EventUpstreamTransferFailed: "upstream_transfer_failed",
	} {
		d := eventDef(event)
		if d == nil || !d.Ops || d.Category != "admin" {
			t.Fatalf("%s 应登记成运营提醒：%+v", event, d)
		}
		known := map[string]bool{"tenant_name": true}
		for _, v := range d.Vars {
			known[v.Name] = true
		}
		texts := []string{}
		for _, part := range []string{"subject", "content"} {
			k := "notice." + key + "." + part
			zh, en := i18n.T("zh", k, nil), i18n.T("en", k, nil)
			if zh == k || en == k || zh == en {
				t.Errorf("%s 中英文要都有：zh=%q en=%q", k, zh, en)
			}
			texts = append(texts, zh, en)
		}
		seeded := false
		for _, s := range seeds {
			if s.Event == event {
				seeded = true
				texts = append(texts, s.Subject, s.Body)
			}
		}
		if !seeded {
			t.Errorf("%s 没有出厂邮件模板", event)
		}
		for _, s := range texts {
			for _, m := range varRe.FindAllStringSubmatch(s, -1) {
				if !known[m[1]] {
					t.Errorf("%s 用到的变量 {%s} 不在变量表里：%s", event, m[1], s)
				}
			}
		}
	}
}
