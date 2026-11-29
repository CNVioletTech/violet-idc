package pluginmarket

import (
	"strings"
	"testing"

	"Printf/backend_template/pkg/market"
)

// 「用不了」有三种完全不同的原因，对应三种完全不同的操作。
// 说错了客户就会做错事：该升级的去买了，该买的去升级了。
func TestDescribe(t *testing.T) {
	mk := func(entitled, inBinary, enabled, needUpgrade bool, since string, price int64) *item {
		return &item{
			Plugin:   market.Plugin{SinceVersion: since, PriceCents: price},
			Entitled: entitled, InBinary: inBinary, Enabled: enabled,
			NeedUpgrade: needUpgrade,
		}
	}

	cases := []struct {
		name       string
		it         *item
		cur        string
		wantStatus string
		mustSay    []string
	}{
		{"没买·付费", mk(false, false, false, false, "2.0.0", 19900), "1.0.0",
			"not_owned", []string{"购买"}},
		{"没买·免费", mk(false, false, false, false, "", 0), "1.0.0",
			"not_owned", []string{"授权"}},
		{"买了·版本太低", mk(true, false, false, true, "2.0.0", 100), "1.0.0",
			"need_upgrade", []string{"2.0.0", "1.0.0"}},
		// dev 版比不出来，但起始版本是已知的，没理由不说
		{"买了·dev版比不出来", mk(true, false, false, false, "2.0.0", 100), "dev",
			"need_upgrade", []string{"2.0.0", "dev"}},
		{"买了·连起始版本都没有", mk(true, false, false, false, "", 100), "dev",
			"need_upgrade", []string{"升级"}},
		{"买了·程序里有·没启用", mk(true, true, false, false, "1.0.0", 100), "1.0.0",
			"owned", []string{"插件配置"}},
		{"已启用", mk(true, true, true, false, "1.0.0", 100), "1.0.0",
			"enabled", nil},
	}

	for _, c := range cases {
		status, hint := describe(c.it, c.cur)
		if status != c.wantStatus {
			t.Errorf("%s: 状态 %q 期望 %q", c.name, status, c.wantStatus)
		}
		for _, must := range c.mustSay {
			if !strings.Contains(hint, must) {
				t.Errorf("%s: 提示里应包含 %q，实际 %q", c.name, must, hint)
			}
		}
		if hint == "" {
			t.Errorf("%s: 提示不能为空 —— 只说状态不说该做什么，客户只能来问客服", c.name)
		}
	}
}
