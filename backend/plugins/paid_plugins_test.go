package plugins

import (
	"testing"

	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/plugin"

	_ "Printf/backend_template/plugins/captcha"
	_ "Printf/backend_template/plugins/mailprovider"
	_ "Printf/backend_template/plugins/notification"
	_ "Printf/backend_template/plugins/payment"
	_ "Printf/backend_template/plugins/provisioner"
	_ "Printf/backend_template/plugins/realname"
	_ "Printf/backend_template/plugins/registrar"
)

// paidPluginNames 官方收费插件清单（AI 那几家按 ai_ 前缀认）。
//
// 收费与否只体现在 Manifest.RequiresLicense 上，改错一个字母就是白送或误锁，
// 而这两种错误都要等客户装完才发现。清单变更必须同时改这里，算是一道确认。
var paidPluginNames = map[string]bool{
	"usdt": true, "wechat": true,
	"dingtalk": true, "wecom": true, "wechat_mp": true,
	"geetest": true, "turnstile": true,
	// 西部数码：注册商 + 企业邮局两个插件，各自一个 slug
	"westcn": true, "westcn_mail": true,
}

func isPaidName(name string) bool {
	return paidPluginNames[name] || (len(name) > 3 && name[:3] == "ai_")
}

// TestPaidPluginsByBuild 两种构建各自该有什么：
//
//   - 不带标签（开源核心，开源仓库就是这样编的）：一个收费插件都不能注册。注册上了说明
//     有收费插件文件漏打了 //go:build paidplugins，那份源码会跟着开源导出泄漏出去；
//   - 带 paidplugins（官方包）：清单里的收费插件都在，且都要授权。
func TestPaidPluginsByBuild(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range plugin.All() {
		m := p.Manifest()
		name := m.Name
		if !edition.PaidPlugins() {
			if m.RequiresLicense || isPaidName(name) {
				t.Errorf("%s 是收费插件，开源核心里不该有（漏打 //go:build paidplugins？）", name)
			}
			continue
		}
		want := isPaidName(name)
		if want {
			seen[name] = true
		}
		if m.RequiresLicense != want {
			t.Errorf("%s: RequiresLicense=%v，期望 %v", name, m.RequiresLicense, want)
		}
	}
	if !edition.PaidPlugins() {
		return
	}
	for name := range paidPluginNames {
		if !seen[name] {
			t.Errorf("清单里的收费插件 %s 没有注册，名字写错了？", name)
		}
	}
	ai := 0
	for name := range seen {
		if len(name) > 3 && name[:3] == "ai_" {
			ai++
		}
	}
	if ai == 0 {
		t.Error("官方包应带 AI 插件，一个都没注册")
	}
}

// 内置免费插件无论 manifest / 市场目录怎么标，都不能要求授权 ——
// 否则客户装完系统连支付宝、邮件都用不了，还以为是没买。
func TestFreePluginsNeverNeedLicense(t *testing.T) {
	old := plugin.PaidLookup
	defer func() { plugin.PaidLookup = old }()
	// 模拟市场目录把它们全标成付费
	plugin.PaidLookup = func(string) (bool, bool) { return true, true }
	for name := range plugin.FreePlugins {
		if plugin.NeedsLicense(plugin.Manifest{Name: name, RequiresLicense: true}) {
			t.Errorf("免费插件 %s 被判定为需要授权", name)
		}
	}
}
