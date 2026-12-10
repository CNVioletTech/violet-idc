package notify_service

import (
	"strings"
	"testing"

	"Printf/backend_template/pkg/i18n"
)

// 2.6.0.0 跟进 #10：管理员手工设置实名状态后通知客户。事件要进目录（后台「通知模板 / 发送设置」才看得到、
// 才能改和关），邮件、短信都有出厂模板，站内信文案两种语言都有、按新状态分两套，且都不带原因。
func TestRealNameStatusSetEventRegistered(t *testing.T) {
	const ev = "realname.status_set"
	if !IsKnownEvent(ev) {
		t.Fatalf("事件 %s 不在目录里：后台通知模板和发送设置里没有它，管理员改不了也关不了", ev)
	}
	d := eventDef(ev)
	if d.Category != "account" || d.Ops {
		t.Fatalf("应是发给客户的账户类事件: %+v", d)
	}
	hasStatus := false
	for _, v := range d.Vars {
		if v.Name == "reason" {
			t.Fatalf("不该给模板开放原因变量（原因是内部备注）: %+v", d.Vars)
		}
		if v.Name == "status" {
			hasStatus = true
		}
	}
	if !hasStatus {
		t.Fatalf("模板变量里要有新状态 {status}: %+v", d.Vars)
	}
	var seed *seedTpl
	for i := range seeds {
		if seeds[i].Event == ev {
			seed = &seeds[i]
		}
	}
	if seed == nil || seed.SMS == "" {
		t.Fatalf("邮件、短信都要有出厂模板: %+v", seed)
	}
	for _, s := range []string{seed.Subject, seed.Body, seed.SMS} {
		if !strings.Contains(s, "{status}") {
			t.Errorf("出厂模板要写出新状态 {status}: %q", s)
		}
	}
	if !strings.Contains(seed.Body, "客服") || !strings.Contains(seed.SMS, "客服") {
		t.Errorf("出厂模板要告诉客户有疑问联系客服: %+v", seed)
	}
}

func TestRealNameStatusSetNoticeTexts(t *testing.T) {
	for _, c := range []struct {
		status int16
		zh, en string
	}{{1, "已实名", "Verified"}, {0, "未实名", "Not verified"}} {
		for _, lang := range []string{"zh", "en"} {
			n := realNameStatusSetNotice(lang, 7, c.status)
			if n == nil {
				t.Fatalf("status=%d lang=%s 应产出通知", c.status, lang)
			}
			want := c.zh
			if lang == "en" {
				want = c.en
			}
			if n.Event != EventRealNameStatusSet || n.TenantID != 7 || !n.SkipNoRcp {
				t.Fatalf("通知字段不对: %+v", n)
			}
			if !strings.Contains(n.Subject, want) || !strings.Contains(n.Content, want) {
				t.Errorf("status=%d lang=%s 标题和正文要写出 %q: %q / %q", c.status, lang, want, n.Subject, n.Content)
			}
			if strings.Contains(n.Subject+n.Content, "{") {
				t.Errorf("占位符没替换: %q / %q", n.Subject, n.Content)
			}
			// 模板变量 {status} 与后台出厂模板同为中文
			if n.Vars["status"] != c.zh {
				t.Errorf("模板变量 status 应为 %q，得到 %q", c.zh, n.Vars["status"])
			}
		}
	}
	// 只有已实名 / 未实名两种；没有租户的不发
	for _, s := range []int16{2, 3, -1} {
		if realNameStatusSetNotice("zh", 7, s) != nil {
			t.Errorf("status=%d 不该产出通知", s)
		}
	}
	if realNameStatusSetNotice("zh", 0, 1) != nil {
		t.Error("没有租户不该产出通知")
	}
	for _, k := range []string{"realname_set_verified", "realname_set_unverified"} {
		for _, part := range []string{"subject", "content"} {
			key := "notice." + k + "." + part
			if zh, en := i18n.T("zh", key, nil), i18n.T("en", key, nil); zh == key || en == key || zh == en {
				t.Errorf("%s 缺文案或漏翻（zh=%q en=%q）", key, zh, en)
			}
		}
	}
}
