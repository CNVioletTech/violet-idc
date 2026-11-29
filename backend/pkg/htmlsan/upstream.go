package htmlsan

import (
	"html"
	"regexp"
	"strings"
)

// 上游商品描述（富文本）进库前的规整。不是安全边界——展示时照旧走白名单净化——
// 只管把上游的存储形态变回「一段正常的 HTML 片段」。

var (
	// 整页外壳：<!DOCTYPE html><html><head>…</head><body> …… </body></html>
	// （魔方 V10 的编辑器按整页保存）。片段里套一层整页没用，摘要/规格行还会把它当正文
	reDocHead = regexp.MustCompile(`(?is)^\s*(?:<!doctype[^>]*>)?\s*(?:<html[^>]*>)?\s*(?:<head\b[^>]*>.*?</head\s*>)?\s*(?:<body[^>]*>)?`)
	reDocTail = regexp.MustCompile(`(?is)(?:</body\s*>)?\s*(?:</html\s*>)?\s*$`)
	// src="/…"、href='/…'：上游站内的根相对地址（不含 //host 协议相对写法）
	reRootRelURL = regexp.MustCompile(`(?i)(\s(?:src|href)\s*=\s*["'])/([^/"'][^"']*|)(["'])`)
)

// LooksEscapedHTML 整段是被转义过一次的 HTML：没有真正的 <，却有 &lt;。
// 魔方 V10 存商品描述时做了 htmlspecialchars，接口原样返回，照抄进库就会在
// 选购页上显示成一串 <!DOCTYPE html> <html> … 的源码（客户反馈）。
func LooksEscapedHTML(s string) bool {
	return !strings.Contains(s, "<") && strings.Contains(s, "&lt;")
}

// NormalizeUpstreamHTML 把上游商品描述变回正常的 HTML 片段：
//   - 整段被转义过一次的，解一层（只解一层：&amp;bull; → &bull;，浏览器再显示成 •）；
//   - 去掉 <!DOCTYPE><html><head><body> 整页外壳；
//   - base 非空时，把 src/href 里的根相对地址（/web/xiaoyue/…）补成上游的绝对地址，
//     否则图标放到我们站上全是裂图。
func NormalizeUpstreamHTML(s, base string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	if LooksEscapedHTML(s) {
		s = html.UnescapeString(s)
	}
	s = reDocHead.ReplaceAllString(s, "")
	s = reDocTail.ReplaceAllString(s, "")
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if low := strings.ToLower(base); strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		s = reRootRelURL.ReplaceAllStringFunc(s, func(m string) string {
			sub := reRootRelURL.FindStringSubmatch(m)
			return sub[1] + base + "/" + sub[2] + sub[3]
		})
	}
	return strings.TrimSpace(s)
}
