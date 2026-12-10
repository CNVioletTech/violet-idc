package notify_service

// 到期提醒里「线路已停止续费」那句话（第三步一期，主人 D 的补充）：只在线路确实关了续费时才补，
// 平时不多出空段落；模板里自己写了 {renew_notice} 的按模板，不再重复补。

import (
	"strings"
	"testing"

	"Printf/backend_template/pkg/mq"
)

func TestAppendRenewNotice(t *testing.T) {
	tpl := "<p>您的服务「{name}」将在 <b>{days}</b> 天后到期。</p>"
	vars := map[string]string{"name": "web-1", "days": "3", "renew_notice": ""}
	plain := Render(tpl, htmlVars(vars))
	if got := appendRenewNotice(tpl, plain, vars, true); got != plain {
		t.Fatalf("没关续费时不应多出段落: %q", got)
	}
	vars["renew_notice"] = "注意：该服务所在的线路「CN2」已停止续费"
	got := appendRenewNotice(tpl, Render(tpl, htmlVars(vars)), vars, true)
	if !strings.HasSuffix(got, "<p>注意：该服务所在的线路「CN2」已停止续费</p>") {
		t.Fatalf("关了续费时应在邮件末尾补一段: %q", got)
	}
	own := "<p>{renew_notice}</p><p>到期 {days} 天</p>"
	if got := appendRenewNotice(own, Render(own, htmlVars(vars)), vars, true); strings.Count(got, "已停止续费") != 1 {
		t.Fatalf("模板自己写了 {renew_notice} 时不应重复: %q", got)
	}
	if got := appendRenewNotice("您的服务{name}将在{days}天后到期", "x", vars, false); got != "x"+vars["renew_notice"] {
		t.Fatalf("短信参考文案应接在末尾: %q", got)
	}
}

func TestExpiringNoticeContent(t *testing.T) {
	n := FromBillingEvent(mq.SubjectServiceExpiring, []byte(`{"tenant_id":0,"name":"web-1","days_left":3}`))
	if n == nil || strings.Contains(n.Content, "停止续费") || n.Vars["renew_notice"] != "" || strings.HasSuffix(n.Content, "\n") {
		t.Fatalf("普通到期提醒应和原来一样: %+v", n)
	}
	n = FromBillingEvent(mq.SubjectServiceExpiring, []byte(`{"tenant_id":0,"name":"web-1","days_left":3,"renew_disabled":true,"route_name":"CN2"}`))
	if n == nil || !strings.Contains(n.Content, "线路「CN2」已停止续费") || !strings.Contains(n.Vars["renew_notice"], "CN2") {
		t.Fatalf("线路停止续费时正文要写明: %+v", n)
	}
}
