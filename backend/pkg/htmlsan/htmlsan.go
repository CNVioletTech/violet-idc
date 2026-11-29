package htmlsan

// Package htmlsan 用户可填内容的输入净化：链接 scheme 白名单 + 富文本 HTML 净化。
//
// 放在 pkg 下而不是 biz/handler/sitecms 里，是因为写进这些表的入口不止一个：
// 后台的站点内容表单走 handler，数据导入（biz/service/data_transfer_service）
// 也能往 site_articles / site_banners / site_solutions 里写。规则只有一份、
// 两边共用，才不会出现"从后台存不进去的东西、换成导入就进去了"。
//
// 为什么必须在**写入**这一侧做：官网的 banner 链接、新闻正文都是原样渲染到
// 公开页面上的。后台账号被钓走、或者一个权限没收紧的运营账号，只要能存进一段
// `javascript:` 链接或 `<script>`，就等于在主站上拿到了持久化 XSS ——
// 访客的会话 Cookie、支付引导页全在射程内。前端转义挡不住这类内容，
// 因为它本来就是"要当 HTML 渲染"的字段。
//
// 实现走 golang.org/x/net/html 的**分词器 + 白名单重写**，不再用正则。
//
// 正则做不了这件事，不是"做得糙"而是"原理上不成立"：正则看到的是字符串，
// 浏览器看到的是一棵按 HTML5 容错规则纠错出来的 DOM，两者对同一段字节的
// 理解可以完全不同。`<scr<script>ipt>`、`<img/src=x/onerror=…>`（用斜杠而非
// 空格分隔属性）、`jav&#x09;ascript:`（实体编码的控制字符）、
// `<p title="</p><img src=x onerror=…>">` 这类输入，正则要么匹配不到、
// 要么删完之后反而拼出一个新的可执行标签。分词器按浏览器同一套规则断句，
// 再把结果**重新序列化**成只含白名单标签/属性的 HTML —— 输出是我们自己拼的，
// 输入里任何没被识别为白名单结构的东西都不可能漏过去。

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// MaxArticleContentLen 新闻正文长度上限。
// 正文进 jsonb/text 列并被首页拉取，没有上限时一次粘贴就能把响应撑到几十 MB。
const MaxArticleContentLen = 200 << 10 // 200KB

// ctrlCharRe URL 里所有会被浏览器忽略/剥掉的字符：C0 控制字符、空白、DEL。
//
// 浏览器在解析 href 之前会把这些剥掉，于是 "java\tscript:"、"java\nscript:"、
// 前导空格 " javascript:" 全都照样执行。判 scheme 之前必须先按同样的规则归一，
// 否则关键字检查看到的和浏览器看到的不是同一个字符串。
var ctrlCharRe = regexp.MustCompile(`[\x00-\x20\x7f]`)

// dataImageRe 允许内联的图片类型白名单。
// svg+xml 被排除在外：它是 XML，可以内嵌 <script> 与事件属性，
// 等价于允许上传一个 HTML 页面。
var dataImageRe = regexp.MustCompile(`(?i)^data:image/(png|jpeg|gif|webp)[;,]`)

// normalizeURL 把 URL 归一到"浏览器实际会解析的样子"再交给 scheme 判断。
//
// 两步缺一不可：
//  1. html.UnescapeString —— HTML 属性值里的 `&#106;avascript:` / `jav&#x09;ascript:`
//     在进入 URL 解析器之前已经被解成 `javascript:`；
//  2. 剥控制字符/空白 —— 见 ctrlCharRe。
func normalizeURL(raw string) string {
	return ctrlCharRe.ReplaceAllString(html.UnescapeString(raw), "")
}

// SafeLink 校验用户填写的链接。
//
// 放行三类：http:// 、https:// 、站内相对路径（不带任何 scheme，含 #锚点 / ?查询）。
// 空串视为"没填"，放行。拒绝的重点是 javascript: / data: / vbscript:
// 这类可执行 scheme，以及 //evil.com 这种协议相对地址（跟随当前协议跳到外站）。
func SafeLink(raw string) bool {
	v := normalizeURL(raw)
	if v == "" {
		return true
	}
	// 反斜杠先归一成斜杠再判。
	//
	// 浏览器在解析 URL 的 authority 位时把 `\` 当作 `/`（WHATWG URL 规范里
	// 两者等价），于是 `/\evil.com` 实际会跳到 http://evil.com —— 一个开放重定向，
	// 而只看 `//` 前缀的检查会把它当成站内相对路径放行。
	// 归一之后 `/\evil.com` → `//evil.com`，落进下面那条协议相对地址的判定里。
	v = strings.ReplaceAll(v, "\\", "/")
	low := strings.ToLower(v)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return true
	}
	// 协议相对地址：浏览器按当前协议跳到外站，等价于一个绝对外链
	if strings.HasPrefix(v, "//") {
		return false
	}
	// 出现在路径/查询/锚点之前的冒号 = 带 scheme。相对路径里不会有这种东西。
	if i := strings.IndexAny(v, ":/?#"); i >= 0 && v[i] == ':' {
		return false
	}
	return true
}

// SafeAssetURL 与 SafeLink 同规则，另外放行 data:image/{png,jpeg,gif,webp}（内联图标常用）。
func SafeAssetURL(raw string) bool {
	v := normalizeURL(raw)
	if strings.HasPrefix(strings.ToLower(v), "data:") {
		return dataImageRe.MatchString(v)
	}
	return SafeLink(v)
}

// AllowedTags 允许出现在正文里的标签。不在表内的标签一律**丢标签、留文字**
// （`<font color=x>红</font>` → `红`），除非它在 dropSubtreeTags 里。
var AllowedTags = map[string]bool{
	"p": true, "br": true, "hr": true,
	"b": true, "strong": true, "i": true, "em": true, "u": true, "s": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"ul": true, "ol": true, "li": true,
	"blockquote": true, "pre": true, "code": true,
	"a": true, "img": true,
	"table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true,
	"span": true, "div": true,
}

// voidTags 自闭合标签：不入栈、不补闭合标签。
var voidTags = map[string]bool{"br": true, "hr": true, "img": true}

// dropSubtreeTags 连子树内容一起丢弃的标签。
//
// 和"丢标签留文字"的区别在于这些标签的**文字内容本身就是代码**
// （script/style 的正文、svg/math 里的 XML 子树），留下来等于没删。
// svg / math 必须在列：它们切换到外来元素（foreign content）命名空间，
// 里面 `<script>`、`<animate onbegin=…>` 照常执行，而白名单只覆盖 HTML 命名空间。
var dropSubtreeTags = map[string]bool{
	"script": true, "style": true, "iframe": true, "object": true, "embed": true,
	"noscript": true, "noembed": true, "noframes": true, "applet": true,
	"template": true, "svg": true, "math": true,
	"form": true, "textarea": true, "select": true, "option": true, "button": true,
	"frame": true, "frameset": true, "xmp": true, "plaintext": true,
	"head": true, "title": true, "base": true, "link": true, "meta": true,
}

// allowedAttrs 属性白名单。
//
// style **不在**表内：`style="background:url(javascript:…)"`、
// `style="behavior:url(#default#time2)"` 之类在旧版浏览器/特定引擎上可执行，
// 而且 CSS 表达式没法用一条 scheme 检查覆盖。排版交给 class。
// on* 事件属性由 renderStartTag 里的前缀判断兜住（白名单本来也不含它们，
// 前缀判断是第二道，防止将来往白名单里误加 "one"/"only" 之类以 on 开头的属性名）。
var allowedAttrs = map[string]bool{
	"href": true, "src": true, "alt": true, "title": true,
	"width": true, "height": true, "class": true, "target": true, "rel": true,
}

// SanitizeHTML 按白名单重写 HTML，返回可以安全渲染的片段。
func SanitizeHTML(in string) string {
	var sb strings.Builder
	z := html.NewTokenizer(strings.NewReader(in))

	open := make([]string, 0, 16) // 已输出且待闭合的标签栈
	skip := 0                     // >0 表示正处在 dropSubtreeTags 的子树里

	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break // io.EOF 或输入损坏，两种都到此为止
		}
		switch tt {
		case html.TextToken:
			if skip == 0 {
				sb.WriteString(html.EscapeString(string(z.Text())))
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			name := strings.ToLower(t.Data)
			if dropSubtreeTags[name] {
				// 自闭合形式没有子树，不必进入 skip 状态
				if tt == html.StartTagToken {
					skip++
				}
				continue
			}
			if skip > 0 || !AllowedTags[name] {
				continue
			}
			sb.WriteString(renderStartTag(name, t.Attr))
			if tt == html.StartTagToken && !voidTags[name] {
				open = append(open, name)
			}
		case html.EndTagToken:
			name := strings.ToLower(z.Token().Data)
			if dropSubtreeTags[name] {
				if skip > 0 {
					skip--
				}
				continue
			}
			if skip > 0 || !AllowedTags[name] || voidTags[name] {
				continue
			}
			// 只闭合栈里真有的标签，并把夹在中间未闭合的一并补上，
			// 保证输出永远是配平的（游离的 </div> 不会漏出去顶破外层版式）。
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] != name {
					continue
				}
				for j := len(open) - 1; j >= i; j-- {
					sb.WriteString("</" + open[j] + ">")
				}
				open = open[:i]
				break
			}
		}
		// 注释、DOCTYPE 一律丢弃：条件注释在旧 IE 上可执行，
		// 而且注释里常被塞进 mXSS 的载荷。
	}
	for i := len(open) - 1; i >= 0; i-- {
		sb.WriteString("</" + open[i] + ">")
	}
	return sb.String()
}

// renderStartTag 重新序列化一个白名单标签：属性逐条过白名单，值一律转义。
func renderStartTag(name string, attrs []html.Attribute) string {
	var b strings.Builder
	b.WriteString("<")
	b.WriteString(name)
	for _, a := range attrs {
		// 带命名空间的属性（xlink:href 等）一律丢：白名单只覆盖 HTML 命名空间
		if a.Namespace != "" {
			continue
		}
		key := strings.ToLower(a.Key)
		if strings.HasPrefix(key, "on") || key == "style" || !allowedAttrs[key] {
			continue
		}
		// a 的 rel 由下面统一写死，不采信输入（否则 rel="" 能把 noopener 顶掉）
		if name == "a" && key == "rel" {
			continue
		}
		switch key {
		case "href":
			if !SafeLink(a.Val) {
				continue
			}
		case "src":
			// 只有 img 能用 data:image/*；别的标签的 src 按普通链接判
			if name == "img" {
				if !SafeAssetURL(a.Val) {
					continue
				}
			} else if !SafeLink(a.Val) {
				continue
			}
		}
		b.WriteString(" ")
		b.WriteString(key)
		b.WriteString(`="`)
		b.WriteString(html.EscapeString(a.Val))
		b.WriteString(`"`)
	}
	// target="_blank" 打开的页面能通过 window.opener 改写原页面地址（反向 tabnabbing），
	// 而 target 是允许属性。统一给所有 a 加上，省得漏一个。
	if name == "a" {
		b.WriteString(` rel="noopener noreferrer"`)
	}
	b.WriteString(">")
	return b.String()
}
