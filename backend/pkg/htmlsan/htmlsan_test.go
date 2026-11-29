package htmlsan

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestSafeLink(t *testing.T) {
	ok := []string{
		"", "https://example.com/a?b=1", "http://example.com",
		"/news-detail.html?id=1", "news-detail.html", "#anchor", "?page=2",
	}
	for _, v := range ok {
		if !SafeLink(v) {
			t.Errorf("SafeLink(%q) = false，应放行", v)
		}
	}
	bad := []string{
		"javascript:alert(1)", "JavaScript:alert(1)", "data:text/html,<script>x</script>",
		"vbscript:msgbox", "//evil.com/x", "java\tscript:alert(1)",
		// 实体编码：属性值经过 HTML 解码后才交给 URL 解析器，
		// 只看原始字符串的检查在这里全部漏过
		"&#106;avascript:alert(1)", "jav&#x09;ascript:alert(1)",
		"jav&#10;ascript:alert(1)", "&#74;avascript:alert(1)",
		// 前导空白/控制字符同样被浏览器剥掉
		"  javascript:alert(1)", "\x01javascript:alert(1)",
	}
	for _, v := range bad {
		if SafeLink(v) {
			t.Errorf("SafeLink(%q) = true，应拒绝", v)
		}
	}
}

// `\` 在 URL 的 authority 位上被浏览器当作 `/`：`/\evil.com` 实际会跳到
// http://evil.com。只看 `//` 前缀的判定会把它当站内相对路径放行，
// 于是官网上任何一个"跳转链接"字段都成了开放重定向（钓鱼跳板）。
func TestSafeLink_RejectsBackslashAuthority(t *testing.T) {
	bad := []string{
		`/\evil.com`,
		`\\evil.com`,
		`\/evil.com`,
		`/\evil.com/path?a=1`,
		"/\\\tevil.com", // 控制字符先被剥掉，剩下的仍是 /\evil.com
		`\\evil.com\path`,
	}
	for _, v := range bad {
		if SafeLink(v) {
			t.Errorf(`SafeLink(%q) = true，应拒绝（浏览器把 \ 当成 / 解析，跳的是外站）`, v)
		}
	}
	// 反斜杠出现在**路径/查询/锚点**里的相对地址不该被误伤
	for _, v := range []string{`/docs/a-b.html`, `?q=a%5Cb`, `#a\b`} {
		if !SafeLink(v) {
			t.Errorf("SafeLink(%q) = false，应放行", v)
		}
	}
}

func TestSafeAssetURL(t *testing.T) {
	for _, v := range []string{
		"data:image/png;base64,iVBORw0KGgo=",
		"data:image/jpeg;base64,/9j/4AAQ",
		"data:image/gif;base64,R0lGOD",
		"data:image/webp;base64,UklGRg",
		"/uploads/a.png", "https://cdn.example.com/a.png", "",
	} {
		if !SafeAssetURL(v) {
			t.Errorf("SafeAssetURL(%q) = false，应放行", v)
		}
	}
	for _, v := range []string{
		// SVG 是 XML，可以内嵌 <script>
		"data:image/svg+xml;base64,PHN2Zz4=",
		"data:image/svg+xml,<svg onload=alert(1)>",
		"data:text/html;base64,PHNjcmlwdD4=",
		"data:application/javascript,alert(1)",
		"data:image/png", // 没有 ;base64 / , 分隔，靠前缀匹配会误放行
		"javascript:alert(1)",
	} {
		if SafeAssetURL(v) {
			t.Errorf("SafeAssetURL(%q) = true，应拒绝", v)
		}
	}
}

// assertSanitizedInvariants 是这组测试真正的断言：把净化结果**重新解析成 DOM**，
// 逐个节点确认没有任何东西越过白名单。
//
// 只用 strings.Contains 查关键字是不够的 —— 恰恰是"看起来像 script 但被转义成
// 文本"和"看起来无害但会被浏览器纠错成标签"这两类情况把正则净化器打穿的。
// 判定标准必须和浏览器一致：解析出来是什么，就检查什么。
func assertSanitizedInvariants(t *testing.T, in, out string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatalf("净化结果无法解析: %v\nIN : %s\nOUT: %s", err, in, out)
	}
	// html.Parse 会补出 html/head/body 这三个包装节点，跳过它们
	wrapper := map[string]bool{"html": true, "head": true, "body": true, "document": true}

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && !wrapper[n.Data] {
			if !AllowedTags[n.Data] {
				t.Errorf("输出含非白名单标签 <%s>\nIN : %s\nOUT: %s", n.Data, in, out)
			}
			for _, a := range n.Attr {
				key := strings.ToLower(a.Key)
				if strings.HasPrefix(key, "on") {
					t.Errorf("输出含事件属性 %s=%q\nIN : %s\nOUT: %s", key, a.Val, in, out)
				}
				if key == "style" {
					t.Errorf("输出含 style 属性 %q\nIN : %s\nOUT: %s", a.Val, in, out)
				}
				if !allowedAttrs[key] {
					t.Errorf("输出含非白名单属性 %s=%q\nIN : %s\nOUT: %s", key, a.Val, in, out)
				}
				if key == "href" && !SafeLink(a.Val) {
					t.Errorf("输出含危险 href %q\nIN : %s\nOUT: %s", a.Val, in, out)
				}
				if key == "src" && !SafeAssetURL(a.Val) {
					t.Errorf("输出含危险 src %q\nIN : %s\nOUT: %s", a.Val, in, out)
				}
			}
			if n.Data == "a" {
				rel := ""
				for _, a := range n.Attr {
					if strings.EqualFold(a.Key, "rel") {
						rel = a.Val
					}
				}
				if !strings.Contains(rel, "noopener") || !strings.Contains(rel, "noreferrer") {
					t.Errorf("<a> 缺少 rel=noopener noreferrer，实际 %q\nOUT: %s", rel, out)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
}

// TestSanitizeHTML_Bypasses 一组能打穿"正则净化器"的载荷。
//
// 前 8 条是分词器改造要挡住的新载荷（正则实现全部漏过或删成更危险的形状），
// 后 3 条是改造前就覆盖的基础用例，一并保留防回归。
func TestSanitizeHTML_Bypasses(t *testing.T) {
	cases := []struct {
		name string
		in   string
		gone []string // 结果里不该出现的片段（小写比较）
		keep []string // 结果里必须保留的片段
	}{
		{
			// 正则删掉内层 <script> 之后，外层残片恰好拼成一个新的 <script>
			name: "标签名被拆开嵌套",
			in:   `<scr<script>ipt>alert(1)</scr</script>ipt>`,
			gone: []string{"<scr"},
		},
		{
			// 属性之间用 / 而不是空格分隔，`\son…=` 这条式子匹配不到
			name: "斜杠分隔的事件属性",
			in:   `<img/src="x"/onerror="alert(1)">`,
			gone: []string{"onerror"},
		},
		{
			// 属性值先被 HTML 解码再交给 URL 解析器：jav<TAB>ascript:
			name: "实体编码的控制字符伪装 scheme",
			in:   `<a href="jav&#x09;ascript:alert(1)">x</a>`,
			gone: []string{"href", "ascript"},
			keep: []string{"x"},
		},
		{
			name: "实体编码的首字母伪装 scheme",
			in:   `<a href="&#106;avascript:alert(1)">x</a>`,
			gone: []string{"href", "avascript"},
			keep: []string{"x"},
		},
		{
			// svg 切到外来元素命名空间，HTML 标签黑名单管不到里面
			name: "svg 子树内的事件属性",
			in:   `<svg><animate onbegin=alert(1) attributeName=x dur=1s></svg>`,
			gone: []string{"<svg", "onbegin", "alert"},
		},
		{
			// 正则把 title 的值当普通文本，删标签时会把引号切断，
			// 剩下的 <img …onerror> 就变成真标签
			name: "属性值里藏闭合标签",
			in:   `<p title="</p><img src=x onerror=alert(1)>">t</p>`,
			gone: []string{"<img"},
			keep: []string{"<p", "t"},
		},
		{
			// style 属性里的 url(javascript:…)，旧实现只删成对的 <style> 标签
			name: "style 属性内的可执行 URL",
			in:   `<div style="background:url(javascript:alert(1))">x</div>`,
			gone: []string{"style", "javascript"},
			keep: []string{"<div", "x"},
		},
		{
			// noscript 的 rawtext 边界与属性引号边界打架（mXSS 的经典形状）
			name: "noscript 边界混淆",
			in:   `<noscript><p title="</noscript><img src=x onerror=alert(1)>"></noscript>`,
			gone: []string{"onerror", "noscript"},
		},

		// —— 改造前已覆盖的三条，保留防回归 ——
		{
			name: "script 连内容一起去掉",
			in:   `<p>正文</p><script>steal(document.cookie)</script>`,
			gone: []string{"script", "steal"},
			keep: []string{"<p>正文</p>"},
		},
		{
			name: "iframe / object / style 连内容一起去掉",
			in:   `<iframe src="//evil"></iframe><object data="x"></object><style>body{}</style>ok`,
			gone: []string{"iframe", "object", "style", "evil"},
			keep: []string{"ok"},
		},
		{
			name: "javascript: 链接只掉属性不掉标签",
			in:   `<a href="javascript:alert(1)">点我</a>`,
			gone: []string{"javascript"},
			keep: []string{"点我", "<a"},
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeHTML(tt.in)
			assertSanitizedInvariants(t, tt.in, got)
			for _, g := range tt.gone {
				if strings.Contains(strings.ToLower(got), strings.ToLower(g)) {
					t.Errorf("结果仍含 %q: %s", g, got)
				}
			}
			for _, k := range tt.keep {
				if !strings.Contains(got, k) {
					t.Errorf("结果缺少 %q: %s", k, got)
				}
			}
			// 净化必须幂等：再跑一遍不能变出新东西，
			// 否则说明输出里还残留着"下一轮才会被解析成标签"的形状
			if again := SanitizeHTML(got); again != got {
				t.Errorf("净化不幂等:\n第一轮: %s\n第二轮: %s", got, again)
			}
		})
	}
}

// TestSanitizeHTML_KeepsLegitContent 白名单不能把正常排版一起吃掉 ——
// 净化器最常见的"改坏"方式是过严，运营发一篇带表格的新闻出来是一片空白。
func TestSanitizeHTML_KeepsLegitContent(t *testing.T) {
	in := `<h2>标题</h2><p>正文<b>加粗</b><em>斜体</em></p>` +
		`<ul><li>一</li><li>二</li></ul>` +
		`<table><thead><tr><th>列</th></tr></thead><tbody><tr><td>值</td></tr></tbody></table>` +
		`<blockquote><pre><code>go build</code></pre></blockquote>` +
		`<a href="https://example.com" target="_blank" title="站外">x</a>` +
		`<img src="/uploads/a.png" alt="图" width="100" height="80" class="cover"><hr><br>`
	got := SanitizeHTML(in)
	assertSanitizedInvariants(t, in, got)
	for _, k := range []string{
		"<h2>", "<b>", "<em>", "<ul>", "<li>", "<table>", "<thead>", "<th>", "<td>",
		"<blockquote>", "<pre>", "<code>", "<hr>", "<br>",
		`href="https://example.com"`, `target="_blank"`, `title="站外"`,
		`src="/uploads/a.png"`, `alt="图"`, `width="100"`, `height="80"`, `class="cover"`,
		"标题", "正文", "go build",
	} {
		if !strings.Contains(got, k) {
			t.Errorf("正常内容被吃掉，缺少 %q\nOUT: %s", k, got)
		}
	}
}

// TestSanitizeHTML_BalancesTags 未闭合/游离的标签必须被配平，
// 否则一篇正文就能把整站版式顶破（例如吞掉页脚）。
func TestSanitizeHTML_BalancesTags(t *testing.T) {
	if got := SanitizeHTML(`<div><p>a`); got != `<div><p>a</p></div>` {
		t.Errorf("未闭合标签未补齐: %s", got)
	}
	if got := SanitizeHTML(`a</div></p>`); got != `a` {
		t.Errorf("游离闭合标签未丢弃: %s", got)
	}
}
