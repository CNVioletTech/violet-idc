package sitecms

import (
	"strings"
	"testing"

	"Printf/backend_template/internal/webassets"

	"github.com/bytedance/sonic"
)

func navPayload(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := sonic.UnmarshalString(raw, &v); err != nil {
		t.Fatalf("测试数据不是合法 JSON: %v", err)
	}
	return v
}

// 出厂种子必须能原样通过后台保存校验：运营打开「顶部导航」不改任何东西直接点保存，不能报错。
func TestDefaultNavPayloadValid(t *testing.T) {
	n, err := normalizeNavPayload(navPayload(t, defaultNavPayload))
	if err != nil {
		t.Fatalf("出厂导航没通过校验: %v", err)
	}
	if len(n.Items) != 7 {
		t.Fatalf("出厂导航应有 7 项, got %d", len(n.Items))
	}
	want := []string{"最新活动", "产品", "解决方案", "基础设施", "客户案例", "开发者", "服务支持"}
	for i, it := range n.Items {
		if it.Label != want[i] {
			t.Errorf("第 %d 项 = %q, want %q", i+1, it.Label, want[i])
		}
	}
	if n.Items[0].MenuKey() != "activities" || n.Items[1].MenuKey() != "products" || n.Items[2].MenuKey() != "solutions" {
		t.Errorf("出厂 key 要与模板 data-menu 一致，子页的 is-current 靠它还原")
	}
	if g := n.Items[5].Groups[0]; g.Style != "icon" || len(g.Links) != 5 || g.Links[4].Badge != "" {
		t.Errorf("开发者第一组应是 5 条图标卡片、最后一条（快速入门）无徽标显示为横幅: %+v", g)
	}
	if len(n.SearchKeywords) != 4 || n.Docs.Link != "/news.html" || n.Console.Label != "控制台" {
		t.Errorf("搜索热词 / 右侧链接与模板不一致: %+v %+v %+v", n.SearchKeywords, n.Docs, n.Console)
	}
}

func TestNormalizeNavPayloadRejects(t *testing.T) {
	cases := map[string]string{
		"伪协议链接":      `{"items":[{"key":"a","label":"A","menu":"none","link":"javascript:alert(1)"}]}`,
		"协议相对地址":     `{"items":[{"key":"a","label":"A","menu":"none","link":"//evil.com"}]}`,
		"无下拉也无链接":    `{"items":[{"key":"a","label":"A","menu":"none"}]}`,
		"名称为空":       `{"items":[{"key":"a","label":" ","menu":"products"}]}`,
		"标识不合规":      `{"items":[{"key":"A b","label":"A","menu":"products"}]}`,
		"标识重复":       `{"items":[{"key":"a","label":"A","menu":"products"},{"key":"a","label":"B","menu":"activities"}]}`,
		"分组占用内置标识":   `{"items":[{"key":"products","label":"A","menu":"groups","groups":[{"title":"g","links":[{"title":"x","link":"/x"}]}]}]}`,
		"分组没有链接":     `{"items":[{"key":"g","label":"A","menu":"groups","groups":[{"title":"g","links":[]}]}]}`,
		"分组链接伪协议":    `{"items":[{"key":"g","label":"A","menu":"groups","groups":[{"title":"g","links":[{"title":"x","link":"data:text/html,1"}]}]}]}`,
		"下拉类型未知":     `{"items":[{"key":"a","label":"A","menu":"mega"}]}`,
		"全部隐藏":       `{"items":[{"key":"a","label":"A","menu":"products","hidden":true}]}`,
		"控制台链接伪协议":   `{"items":[{"key":"a","label":"A","menu":"products"}],"console":{"label":"控制台","link":"javascript:x"}}`,
		"空配置":        `{"items":[]}`,
		"搜索热词过多":     `{"items":[{"key":"a","label":"A","menu":"products"}],"search_keywords":["1","2","3","4","5","6","7","8","9","10","11"]}`,
		"自定义分组一个都没有": `{"items":[{"key":"g","label":"A","menu":"groups","groups":[]}]}`,
	}
	for name, raw := range cases {
		if _, err := normalizeNavPayload(navPayload(t, raw)); err == nil {
			t.Errorf("%s: 应被拒绝", name)
		}
	}
}

func TestNormalizeNavPayloadCleans(t *testing.T) {
	n, err := normalizeNavPayload(navPayload(t, `{"items":[
		{"key":"p","label":" 产品 ","menu":"products","link":"/x","new_window":true},
		{"key":"g","label":"方案","menu":"groups","link":"/ignored","groups":[
			{"title":"","links":[]},
			{"title":"行业","style":"weird","links":[{"title":"","link":"/x"},{"title":" 金融 ","link":" /f.html "}]}]},
		{"key":"l","label":"支持","link":"/#support"}],
		"search_keywords":[" 云服务器 ",""]}`))
	if err != nil {
		t.Fatalf("应通过: %v", err)
	}
	if p := n.Items[0]; p.Label != "产品" || p.Link != "" || p.NewWindow {
		t.Errorf("带下拉的项不该留链接/新窗口: %+v", p)
	}
	g := n.Items[1]
	if g.Link != "" || len(g.Groups) != 1 || g.Groups[0].Style != "list" || len(g.Groups[0].Links) != 1 ||
		g.Groups[0].Links[0].Title != "金融" || g.Groups[0].Links[0].Link != "/f.html" {
		t.Errorf("空分组/空行应丢掉、样式兜底为 list、首尾空白去掉: %+v", g)
	}
	if n.Items[2].Menu != webassets.NavMenuNone {
		t.Errorf("没写下拉类型按 none: %q", n.Items[2].Menu)
	}
	if len(n.SearchKeywords) != 1 || n.SearchKeywords[0] != "云服务器" {
		t.Errorf("热词应去空: %v", n.SearchKeywords)
	}
	// 规整后落库的 JSON 能被首屏注入侧原样解析
	b, _ := sonic.MarshalString(n)
	if p := webassets.ParseNav(b); p == nil || len(p.Items) != 3 || !strings.Contains(b, `"menu":"groups"`) {
		t.Errorf("规整后的结构首屏注入侧读不回来: %s", b)
	}
}
