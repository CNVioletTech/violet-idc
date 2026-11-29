package plugin

import (
	"testing"

	"Printf/backend_template/pkg/plugin"
)

// 这条线两边错了都很糟：放松了商城白做，收紧了客户被锁在改不了的状态里。
func TestAllowToggle(t *testing.T) {
	free := plugin.Manifest{Name: "alipay"}
	paid := plugin.Manifest{Name: "pve", RequiresLicense: true}

	owns := func(names ...string) func(string) bool {
		set := map[string]bool{}
		for _, n := range names {
			set[n] = true
		}
		return func(n string) bool { return set[n] }
	}

	cases := []struct {
		name     string
		mf       plugin.Manifest
		enabling bool
		entitled func(string) bool
		want     bool
		why      string
	}{
		{"免费插件启用", free, true, owns(), true, "内置插件不该被授权挡住"},
		{"免费插件停用", free, false, owns(), true, ""},
		{"付费插件·没买·启用", paid, true, owns(), false,
			"没买就能启用的话，整个商城白做"},
		{"付费插件·没买·停用", paid, false, owns(), true,
			"授权到期后必须还能把插件关掉，否则卡在改不了的状态"},
		{"付费插件·买了·启用", paid, true, owns("pve"), true, ""},
		{"付费插件·买了别的·启用", paid, true, owns("aliyun-ecs"), false,
			"买了 A 不能开 B"},
	}
	for _, c := range cases {
		if got := allowToggle(c.mf, c.enabling, c.entitled); got != c.want {
			t.Errorf("%s: 期望 %v 实际 %v —— %s", c.name, c.want, got, c.why)
		}
	}
}
