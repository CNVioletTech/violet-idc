package sitecms

import (
	"strings"
	"testing"
)

func TestNormalizeBrandColor(t *testing.T) {
	ok := map[string]string{
		"":          "",
		"   ":       "",
		"#409EFF":   "#409eff",
		"409eff":    "#409eff",
		" #0052d9 ": "#0052d9",
		"#abc":      "#aabbcc",
		"F60":       "#ff6600",
	}
	for in, want := range ok {
		got, err := normalizeConfigValue("site.brand_color", in)
		if err != nil || got != want {
			t.Errorf("brand_color(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// 会被写进 CSS 变量：任何不是纯十六进制色值的东西都要拒
	for _, bad := range []string{"red", "#12345", "#1234567", "#ggg000", "rgb(1,2,3)", "#fff;background:url(x)", "#40 9eff"} {
		if _, err := normalizeConfigValue("site.brand_color", bad); err == nil {
			t.Errorf("brand_color(%q) 应被拒绝", bad)
		}
	}
}

func TestNormalizeSellingPoints(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"[]", ""},
		{`[{"title":"  ","desc":""}]`, ""},
		{`[{"title":" 分钟级开通 ","desc":" 下单后自动交付 "}]`, `[{"title":"分钟级开通","desc":"下单后自动交付"}]`},
		// 全空的条目丢掉后不足 3 条也算合法
		{`[{"title":"a","desc":""},{"title":"","desc":""},{"title":"b","desc":"c"},{"title":"","desc":"d"}]`,
			`[{"title":"a","desc":""},{"title":"b","desc":"c"},{"title":"","desc":"d"}]`},
		// 多余字段丢弃
		{`[{"title":"a","desc":"b","icon":"x"}]`, `[{"title":"a","desc":"b"}]`},
	}
	for _, c := range cases {
		got, err := normalizeConfigValue("login.selling_points", c.in)
		if err != nil || got != c.want {
			t.Errorf("selling_points(%s) = %s, %v; want %s", c.in, got, err, c.want)
		}
	}
	bad := []string{
		`{"title":"a"}`,
		`not json`,
		`[{"title":"1"},{"title":"2"},{"title":"3"},{"title":"4"}]`,
		`[{"title":"` + strings.Repeat("长", 21) + `"}]`,
		`[{"title":"a","desc":"` + strings.Repeat("长", 61) + `"}]`,
	}
	for _, in := range bad {
		if _, err := normalizeConfigValue("login.selling_points", in); err == nil {
			t.Errorf("selling_points(%s) 应被拒绝", in)
		}
	}
}

func TestNormalizeConfigValuePassThrough(t *testing.T) {
	for _, k := range []string{"site.name", "login.notice", "menu.custom"} {
		if got, err := normalizeConfigValue(k, "  原样  "); err != nil || got != "  原样  " {
			t.Errorf("%s 不该被改动: %q, %v", k, got, err)
		}
	}
}
