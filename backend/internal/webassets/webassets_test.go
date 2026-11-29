package webassets

import (
	"strings"
	"testing"
)

func TestParseRange(t *testing.T) {
	cases := []struct {
		h          string
		size       int
		start, end int
		ok         bool
	}{
		{"bytes=0-99", 1000, 0, 99, true},
		{"bytes=900-", 1000, 900, 999, true},
		{"bytes=-100", 1000, 900, 999, true},
		{"bytes=0-5000", 1000, 0, 999, true},
		{"bytes=1000-", 1000, 0, 0, false},
		{"bytes=5-3", 1000, 0, 0, false},
		{"bytes=0-1,5-6", 1000, 0, 0, false},
		{"items=0-1", 1000, 0, 0, false},
		{"bytes=0-", 0, 0, 0, false},
	}
	for _, c := range cases {
		s, e, ok := parseRange(c.h, c.size)
		if ok != c.ok || s != c.start || e != c.end {
			t.Errorf("%q size=%d: got (%d,%d,%v) want (%d,%d,%v)", c.h, c.size, s, e, ok, c.start, c.end, c.ok)
		}
	}
}

func TestCleanRel(t *testing.T) {
	if got := cleanRel("../../etc/passwd"); got != "etc/passwd" {
		t.Fatalf("cleanRel 应把 .. 清掉, got %q", got)
	}
	if got := cleanRel(""); got != "" {
		t.Fatalf("空路径应返回空, got %q", got)
	}
	if got := cleanRel("/a/./b/"); got != "a/b" {
		t.Fatalf("got %q", got)
	}
}

func TestContentType(t *testing.T) {
	for ext, want := range map[string]string{"a.woff2": "font/woff2", "a.mp4": "video/mp4", "a.js": "text/javascript", "a.css": "text/css", "a.unknownext": "application/octet-stream"} {
		if got := contentType(ext); !strings.HasPrefix(got, want) {
			t.Errorf("%s: got %q want prefix %q", ext, got, want)
		}
	}
}

const sampleHome = `<!doctype html><html><head>
<title>星云云 - 稳定、安全、专业的云服务平台</title>
<meta name="description" content="旧描述">
<meta name="keywords" content="旧关键词">
<link rel="icon" href="/favicon.ico">
</head><body>
<a class="brand" href="/" aria-label="星云云首页"><span data-site-name>星云云</span></a>
<p data-site-slogan>稳定、安全、专业的云服务平台</p>
<p data-site-copyright>© 2026 Nimbus Cloud. 保留所有权利。</p>
<p data-site-notice>页面内容用于模板展示，实际服务信息以平台发布为准。</p>
</body></html>`

func TestIsStatic(t *testing.T) {
	for p, want := range map[string]bool{
		"/": true, "/console/": true, "/console/assets/index-abc.js": true, "/product.html": true,
		"/api/v1/admin/login": false, "/zjmf/x": false, "/health": false, "/metrics": false,
		"/shop": false, "/shop/": false, "/templates/x/a.css": false, "/uploads/a.png": false,
	} {
		if got := IsStatic(p); got != want {
			t.Errorf("IsStatic(%q)=%v want %v", p, got, want)
		}
	}
}

// 导航配置的解析与「显不显示」的判断。
func TestParseNavAndShown(t *testing.T) {
	if ParseNav("") != nil || ParseNav(`{"items":[]}`) != nil || ParseNav("{写坏了") != nil {
		t.Fatal("空的、没有条目的、写坏的导航配置都应当没配")
	}
	n := ParseNav(`{"items":[{"key":"a","label":"产品","menu":"products"},{"label":" ","menu":"none"},{"key":"x","label":"隐藏的","hidden":true}]}`)
	if n == nil || len(n.Items) != 3 {
		t.Fatalf("解析不对: %+v", n)
	}
	if !n.Items[0].Shown() || n.Items[1].Shown() || n.Items[2].Shown() {
		t.Error("没名字的、隐藏的导航项不该显示")
	}
	if n.Items[0].MenuKey() != NavMenuProducts {
		t.Errorf("产品菜单的面板名不对: %q", n.Items[0].MenuKey())
	}
}
