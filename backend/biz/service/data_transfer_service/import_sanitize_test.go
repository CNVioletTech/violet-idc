package data_transfer_service

import (
	"strings"
	"testing"
)

// 官网内容表的三张表都必须有净化规则，否则导入就是一条绕过 sitecms 净化器的旁路。
func TestSiteSanitizeRules_CoverAllowedSiteTables(t *testing.T) {
	for _, tb := range []string{"site_articles", "site_banners", "site_solutions"} {
		if !allowedTransferTables[tb] {
			t.Fatalf("%s 不在导入白名单里了，规则表需要同步更新", tb)
		}
		if siteSanitizeRules[tb] == nil {
			t.Errorf("%s 在导入白名单里却没有净化规则", tb)
		}
	}
	// 非官网表不该被误伤（净化纯业务数据会把 & < 转义得面目全非）
	if siteSanitizeRules["orders"] != nil {
		t.Error("orders 不该有富文本净化规则")
	}
}

// 正文里的可执行内容会被重写掉，而不是原样落库。
func TestSanitizeSiteRow_RewritesArticleHTML(t *testing.T) {
	row := map[string]string{
		"title":   "上线公告",
		"content": `<p>正常</p><script>fetch('/api/v1/admin/users')</script><a href="javascript:alert(1)">点我</a>`,
	}
	if err := sanitizeSiteRow(siteSanitizeRules["site_articles"], row); err != nil {
		t.Fatalf("正文应当被改写而不是整行拒绝: %v", err)
	}
	got := row["content"]
	if strings.Contains(strings.ToLower(got), "<script") {
		t.Errorf("script 标签没被清掉: %s", got)
	}
	if strings.Contains(strings.ToLower(got), "javascript:") {
		t.Errorf("javascript: 链接没被清掉: %s", got)
	}
	if !strings.Contains(got, "<p>正常</p>") {
		t.Errorf("正常内容被误删: %s", got)
	}
	if row["title"] != "上线公告" { // 纯文本列不参与净化
		t.Errorf("标题被动过: %s", row["title"])
	}
}

// 链接列不合规 = 拒绝整行。悄悄清空会让人以为导入成功了，点下去才发现按钮没反应。
func TestSanitizeSiteRow_RejectsUnsafeLinks(t *testing.T) {
	cases := []struct {
		table string
		row   map[string]string
	}{
		{"site_banners", map[string]string{"btn_link": "javascript:alert(1)"}},
		{"site_banners", map[string]string{"btn_link": `/\evil.com`}}, // 反斜杠开放重定向
		{"site_banners", map[string]string{"image_url": "data:image/svg+xml,<svg onload=alert(1)>"}},
		{"site_articles", map[string]string{"cover_url": "javascript:alert(1)"}},
		{"site_solutions", map[string]string{"image_url": "vbscript:msgbox(1)"}},
	}
	for _, c := range cases {
		if err := sanitizeSiteRow(siteSanitizeRules[c.table], c.row); err == nil {
			t.Errorf("%s %v 应当被拒绝", c.table, c.row)
		}
	}
}

// 正常内容不能被误伤。
func TestSanitizeSiteRow_AcceptsLegitValues(t *testing.T) {
	cases := []struct {
		table string
		row   map[string]string
	}{
		{"site_banners", map[string]string{"btn_link": "/products.html?id=1", "image_url": "https://cdn.example.com/a.png"}},
		{"site_banners", map[string]string{"btn_link": "", "image_url": ""}},
		{"site_articles", map[string]string{"cover_url": "/static/cover.png", "content": "<p>你好 &amp; 再见</p>"}},
		{"site_solutions", map[string]string{"image_url": "data:image/png;base64,iVBORw0KGgo="}},
	}
	for _, c := range cases {
		if err := sanitizeSiteRow(siteSanitizeRules[c.table], c.row); err != nil {
			t.Errorf("%s %v 应当放行: %v", c.table, c.row, err)
		}
	}
}
