// Package storefront 官网：Go 模板服务端渲染 + 内嵌的样式、脚本与默认配图。
//
// 为什么服务端渲染而不是「静态页 + 脚本拉数据」（2.5.0.0 之前的做法）：
//   - 搜索引擎和分享卡片拿到的就是真实内容，不是模板占位文案；
//   - 访客不会先看到一屏演示内容、过一两秒再被换成真实内容；
//   - 「没配的栏目整块不显示」在服务端就定了，不用脚本事后去删节点。
//
// 这个包只管「拿到数据 → 出 HTML」和静态资源，不碰数据库。数据由
// biz/handler/sitecms 拼成 data.go 里的类型再传进来。
package storefront

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"mime"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

//go:embed assets tpl
var embedded embed.FS

// AssetPrefix 官网静态资源的 URL 前缀。选一个不会和页面地址、接口、控制台撞的名字。
const AssetPrefix = "/_sf/"

type asset struct {
	data  []byte
	ctype string
	etag  string
}

var (
	assetOnce sync.Once
	assets    map[string]*asset
)

func loadAssets() {
	assets = map[string]*asset{}
	_ = fs.WalkDir(embedded, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, err := embedded.ReadFile(p)
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(data)
		ct := mime.TypeByExtension(path.Ext(p))
		if path.Ext(p) == ".webp" {
			ct = "image/webp"
		}
		if ct == "" {
			ct = "application/octet-stream"
		}
		assets[strings.TrimPrefix(p, "assets/")] = &asset{data: data, ctype: ct, etag: hex.EncodeToString(sum[:6])}
		return nil
	})
}

// AssetURL 内置资源的地址，带内容哈希做版本号：文件变了地址就变，可以放心长缓存。
// 找不到的名字原样返回（不带版本），页面上会是一个 404，比模板直接报错好排查。
func AssetURL(name string) string {
	assetOnce.Do(loadAssets)
	if a, ok := assets[name]; ok {
		return AssetPrefix + name + "?v=" + a.etag
	}
	return AssetPrefix + name
}

// HasAsset 有没有这个内置资源。
func HasAsset(name string) bool {
	assetOnce.Do(loadAssets)
	_, ok := assets[name]
	return ok
}

// AssetHandler 提供 /_sf/* 下的内置资源。
func AssetHandler() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		assetOnce.Do(loadAssets)
		rel := strings.TrimPrefix(path.Clean("/"+c.Param("filepath")), "/")
		a, ok := assets[rel]
		if !ok {
			c.AbortWithStatus(consts.StatusNotFound)
			return
		}
		etag := `"` + a.etag + `"`
		c.Response.Header.Set("ETag", etag)
		if c.Query("v") == a.etag {
			c.Response.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			c.Response.Header.Set("Cache-Control", "public, max-age=3600")
		}
		if string(c.Request.Header.Peek("If-None-Match")) == etag {
			c.SetStatusCode(consts.StatusNotModified)
			return
		}
		c.Response.Header.SetContentType(a.ctype)
		c.SetStatusCode(consts.StatusOK)
		c.Response.SetBodyRaw(a.data)
	}
}

var reColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Image 把配置里的图标 / 配图值变成地址：
//   - 以 / 或 http(s):// 开头的当作上传的图片地址，原样用；
//   - 其余当作内置图名（如 icons-promo-1、hero-cloud），取内置资源；
//   - 空值或认不出的名字用 fallback 这张内置图。
func Image(v, fallback string) string {
	v = strings.TrimSpace(v)
	switch {
	case strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//"),
		strings.HasPrefix(v, "https://"), strings.HasPrefix(v, "http://"):
		return v
	case v != "" && HasAsset("img/"+v+".webp"):
		return AssetURL("img/" + v + ".webp")
	case fallback != "":
		return AssetURL("img/" + fallback + ".webp")
	}
	return ""
}

// SafeURL 只放行站内相对路径、锚点和 http(s)；javascript: 之类一律变成 #。
// html/template 自己也会拦，这里再拦一次是为了让结果是「#」而不是「#ZgotmplZ」。
func SafeURL(u string) string {
	u = strings.TrimSpace(u)
	switch {
	case u == "":
		return "#"
	case strings.HasPrefix(u, "//"):
		return "#"
	case strings.HasPrefix(u, "/"), strings.HasPrefix(u, "#"), strings.HasPrefix(u, "?"),
		strings.HasPrefix(u, "https://"), strings.HasPrefix(u, "http://"),
		strings.HasPrefix(u, "mailto:"), strings.HasPrefix(u, "tel:"):
		return u
	}
	// 「news.html」这类不带斜杠的站内相对地址
	if !strings.Contains(u, ":") {
		return "/" + u
	}
	return "#"
}

var funcs = template.FuncMap{
	"asset": AssetURL,
	"img":   Image,
	"url":   SafeURL,
	"lines": func(s string) []string {
		out := []string{}
		for _, l := range strings.Split(strings.ReplaceAll(s, "\\n", "\n"), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	},
	"add":  func(a, b int) int { return a + b },
	"mod":  func(a, b int) int { return a % b },
	"pad2": func(n int) string { return fmt.Sprintf("%02d", n) },
	"seq": func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	},
	"external": func(u string) bool { return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") },
	// pick 按下标在一组内置图名里轮着取：分类没配图标时用
	"pick": func(i int, names ...string) string {
		if len(names) == 0 {
			return ""
		}
		return names[i%len(names)]
	},
	"pct": func(f float64) string { return fmt.Sprintf("%.2f", f) },
	// plist 产品列表页的地址：分类、地区、排序三个筛选条件，空的不带
	"plist": func(cat, region, sort string) string {
		q := url.Values{}
		if cat != "" {
			q.Set("cat", cat)
		}
		if region != "" {
			q.Set("region", region)
		}
		if sort != "" {
			q.Set("sort", sort)
		}
		if len(q) == 0 {
			return "/products.html"
		}
		return "/products.html?" + q.Encode()
	},
	// kv 把「名称|值」拆成两段
	"kv": func(s string) []string {
		a, b, _ := strings.Cut(s, "|")
		return []string{strings.TrimSpace(a), strings.TrimSpace(b)}
	},
	// dots 把「2核2G · 40G SSD · 30M」这样用间隔号写的规格拆成几个小标签；没有间隔号返回 nil
	"dots": func(s string) []string {
		if !strings.Contains(s, "·") {
			return nil
		}
		var out []string
		for _, p := range strings.Split(s, "·") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	},
	// arc 地图上从核心机房到另一个机房的连线（二次贝塞尔，坐标是百分比）
	"arc": func(hub *Node, n Node) string {
		dx, dy := n.X-hub.X, n.Y-hub.Y
		lift := 0.38 * math.Sqrt(dx*dx+dy*dy)
		if lift < 5 {
			lift = 5
		}
		return fmt.Sprintf("M%.2f %.2f Q%.2f %.2f %.2f %.2f", hub.X, hub.Y, (n.X+hub.X)/2, (n.Y+hub.Y)/2-lift, n.X, n.Y)
	},
}

var (
	tplMu    sync.Mutex
	tplCache = map[string]*template.Template{}
)

// pageTemplate 页面模板 = 外壳（layout + 各局部）+ 这一页自己的文件。
func pageTemplate(page string) (*template.Template, error) {
	tplMu.Lock()
	defer tplMu.Unlock()
	if t, ok := tplCache[page]; ok {
		return t, nil
	}
	t, err := template.New("layout.gohtml").Funcs(funcs).ParseFS(embedded, "tpl/layout.gohtml", "tpl/partials.gohtml", "tpl/"+page+".gohtml")
	if err != nil {
		return nil, err
	}
	tplCache[page] = t
	return t, nil
}

// Render 渲染一个页面。page 是 tpl/ 下的文件名（不带扩展名），如 "home"。
func Render(page string, p *Page) ([]byte, error) {
	t, err := pageTemplate(page)
	if err != nil {
		return nil, err
	}
	if reColor.MatchString(p.Site.Brand) {
		// 颜色值过了正则才拼进样式，不会被注入别的东西
		p.CSS = template.CSS(BrandCSS(p.Site.Brand))
	}
	if p.Page == "" {
		p.Page = page
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, p); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MiniMarkdown 把后台填的纯文本变成段落：空行分段，单个换行是 <br>，
// 「# 标题」是小标题，**粗体** 是粗体。先整体转义再加标签，填什么都不会变成可执行的 HTML。
// 活动说明、帮助文档正文用它（这两处后台是纯文本框，不是富文本编辑器）。
func MiniMarkdown(src string) template.HTML {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	var b strings.Builder
	for _, blk := range regexp.MustCompile(`\n{2,}`).Split(strings.TrimSpace(src), -1) {
		blk = strings.TrimSpace(blk)
		if blk == "" {
			continue
		}
		esc := template.HTMLEscapeString(blk)
		if m := reMdHeading.FindStringSubmatch(esc); m != nil {
			b.WriteString("<h2>" + m[1] + "</h2>")
			continue
		}
		esc = reMdBold.ReplaceAllString(esc, "<b>$1</b>")
		b.WriteString("<p>" + strings.ReplaceAll(esc, "\n", "<br>") + "</p>")
	}
	return template.HTML(b.String())
}

var (
	reMdHeading = regexp.MustCompile(`^#{1,4}\s+(.+)$`)
	reMdBold    = regexp.MustCompile(`\*\*(.+?)\*\*`)
)

// RenderShell 只渲染页头和页脚两块 HTML。控制台的访客选购页（商品目录、选购、购物车）
// 把它们套在页面上下，访客看到的导航和页脚就与官网完全一致，也跟着后台装修走。
func RenderShell(p *Page) (header, footer string, err error) {
	t, err := pageTemplate("notfound") // 任取一页：要的是 layout + partials 里的局部模板
	if err != nil {
		return "", "", err
	}
	var h, f bytes.Buffer
	if err = t.ExecuteTemplate(&h, "shell-header", p); err != nil {
		return "", "", err
	}
	if err = t.ExecuteTemplate(&f, "shell-footer", p); err != nil {
		return "", "", err
	}
	return h.String(), f.String(), nil
}

// BrandCSS 品牌主色的内联样式（:host 是给嵌进 Shadow DOM 的页头页脚用的）。颜色不合法返回空。
func BrandCSS(brand string) string {
	if !reColor.MatchString(brand) {
		return ""
	}
	return ":root,:host{--brand:" + strings.ToLower(brand) + "}"
}
