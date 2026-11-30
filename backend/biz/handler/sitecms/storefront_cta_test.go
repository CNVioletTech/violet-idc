package sitecms

import "testing"

// 官网 CTA：访客标题不变；已登录客户换成和「进入控制台」按钮对应的一句（模板里按 data-auth / data-authed 显隐）。
func TestSfCTATitles(t *testing.T) {
	cta := sfCTA(nil)
	if cta.Title != "现在注册，开通你的第一个服务" {
		t.Errorf("访客标题变了: %q", cta.Title)
	}
	if cta.AuthedTitle != "欢迎回来，进入控制台管理你的服务" {
		t.Errorf("已登录客户的标题不对: %q", cta.AuthedTitle)
	}
}
