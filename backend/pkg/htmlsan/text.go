package htmlsan

import (
	"strings"

	"golang.org/x/net/html"
)

// lineBreakTags 转文本时前后换行的块级标签：每个 <li>、<p>、<br> 自成一行。
var lineBreakTags = map[string]bool{
	"br": true, "p": true, "div": true, "li": true, "tr": true, "hr": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"ul": true, "ol": true, "dl": true, "dt": true, "dd": true, "table": true, "thead": true, "tbody": true,
	"section": true, "article": true, "header": true, "footer": true, "blockquote": true, "pre": true,
}

// HTMLToText 把商品简介这类「可能是 HTML 的短文本」转成纯文本行（\n 分隔）：
// 块级标签换成换行，其余标签去掉，实体（&nbsp; &amp;…）解码，script / style / svg 等连内容整段丢掉；
// 表格同一行的单元格之间补「：」，两列的规格表（<td>内存</td><td>4G</td>）直接成「内存：4G」。
// 每行去掉首尾空白、行内连续空白合成一个，空行丢掉。
//
// 结果是纯文字，调用方照旧当文字显示（Go 模板会转义），不引入任何 HTML 渲染，所以没有 XSS 面。
// 用在官网商品卡片：上游同步、魔方迁移来的简介原样是 HTML（<li><strong>内存：</strong>4G</li>），
// 不转的话卡片上露出尖括号、规格格子也拆不出来。不含 < 和 & 的纯文本原样返回（和以前完全一样）。
func HTMLToText(s string) string {
	if !strings.ContainsAny(s, "<&") {
		return s
	}
	var sb strings.Builder
	z := html.NewTokenizer(strings.NewReader(s))
	skip, cells := 0, 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.TextToken:
			if skip == 0 {
				sb.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			tag := strings.ToLower(string(name))
			if dropSubtreeTags[tag] {
				if tt == html.StartTagToken && !voidTags[tag] {
					skip++
				}
				continue
			}
			if skip > 0 {
				continue
			}
			switch {
			case tag == "tr":
				cells = 0
				sb.WriteByte('\n')
			case tag == "td" || tag == "th":
				if cells > 0 {
					sb.WriteString("：")
				}
				cells++
			case lineBreakTags[tag]:
				sb.WriteByte('\n')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			tag := strings.ToLower(string(name))
			if dropSubtreeTags[tag] {
				if skip > 0 {
					skip--
				}
				continue
			}
			if skip == 0 && lineBreakTags[tag] {
				sb.WriteByte('\n')
			}
		}
	}
	lines := strings.Split(strings.ReplaceAll(sb.String(), "\u00a0", " "), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
