package plugins

import (
	"testing"

	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/plugin"

	_ "Printf/backend_template/plugins/captcha"
	_ "Printf/backend_template/plugins/notification"
	_ "Printf/backend_template/plugins/payment"
	_ "Printf/backend_template/plugins/provisioner"
)

// TestCommunityPaidPlugins 社区版的收费插件清单（商业版见 paid_plugins_test.go）。
//
//   - 自行从开源源码编译（-tags community）：一个收费插件都不能有——源码本来就不该在开源仓库里，
//     注册上了说明有文件漏打了 build tag；
//   - 官方编译（-tags community,paidplugins）：预置的收费插件都在，且都要授权；
//     西部数码随域名 / 企业邮箱一起只在商业版里，社区版没有。
func TestCommunityPaidPlugins(t *testing.T) {
	paid := map[string]bool{
		"usdt": true, "wechat": true,
		"dingtalk": true, "wecom": true, "wechat_mp": true,
		"geetest": true, "turnstile": true,
	}
	commercialOnly := map[string]bool{"westcn": true, "westcn_mail": true, "mail_mock": true, "registrar_mock": true}
	seen := map[string]bool{}
	for _, p := range plugin.All() {
		m := p.Manifest()
		name := m.Name
		isAI := len(name) > 3 && name[:3] == "ai_"
		if commercialOnly[name] {
			t.Errorf("%s 是商业版插件，社区版构建里不该注册", name)
		}
		if !edition.PaidPlugins() {
			if m.RequiresLicense || paid[name] || isAI {
				t.Errorf("%s 是收费插件，开源构建里不该有（漏打 //go:build !community || paidplugins？）", name)
			}
			continue
		}
		want := paid[name] || isAI
		if want {
			seen[name] = true
		}
		if m.RequiresLicense != want {
			t.Errorf("%s: RequiresLicense=%v，期望 %v", name, m.RequiresLicense, want)
		}
	}
	if edition.PaidPlugins() {
		for name := range paid {
			if !seen[name] {
				t.Errorf("官方社区版应预置收费插件 %s，没有注册", name)
			}
		}
	}
}
