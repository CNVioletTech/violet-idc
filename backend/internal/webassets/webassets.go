// Package webassets 把管理控制台 SPA 编译进二进制，由 Hertz 直接提供。
//
// 为什么内嵌而不是 nginx 托管：在线更新（pkg/selfupdate）换的是一个二进制。
// 前端放在 web 镜像里的话，客户点一次"在线更新"只换了后端，绝大多数版本
// 都带前端改动，等于升了半个版本。内嵌之后"一个文件就是一个版本"，
// 更新、离线安装包、回滚都只围绕这一个文件。代价是二进制大几十 MB，可以接受。
//
// 目录由 `make web-assets` 填充（仓库里只有占位 .keep）：
//
//	console/   ← 新控制台 code_console/apps/web-ele 的 dist/（VITE_BASE=/console/，html5 路由）
//	classic/   ← 经典版控制台 code_eleadmim 的 dist/（vite build --base /classic/），只有商业版带
//
// 没填充时 Available() 为 false，启动只打一条 Warn，/console/ 回 404——
// 本地开发走 vite dev server，不该被这个挡住。
//
// 两套控制台都用普通路径路由（不带 #）：/console/ 下不存在的路径一律回 index.html，交给前端路由。
// 旧链接 /console/e/<入口码>、/console/register?ref=、/console/status、/console/impersonate、
// /console/oauth/authorize 由新控制台的路由接住。
//
// 商业版可以全站切到经典版（classic.go）：切了以后 /console/ 下的页面一律跳到 /classic/ 同一路径，
// 静态资源照常给；某个浏览器想临时用另一套，地址后面带 ?ui=new / ?ui=classic（?ui=auto 恢复跟随全站）。
// 切换开关在新控制台的 /console/sys/console-ui，经典版页面右下角有个后端注入的「切换到新版控制台」入口，
// 带着 ?ui=new 过去，所以切到经典版以后照样能切回来，经典版的代码一行没改。
//
// 官网不在这里：2.5.0.0 起官网由 internal/storefront 用 Go 模板服务端渲染
// （页面路由见 biz/handler/sitecms/storefront_pages.go），不再是内嵌的静态站。
//
// 路由上挂在 NoRoute：所有 API 路由与官网页面路由优先，剩下的才轮到这里。
// /api、/zjmf 前缀的未知路径保持 404 JSON，不会被 SPA 兜底吞掉。
package webassets

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"mime"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

//go:embed all:console
var embedded embed.FS

const (
	consoleDir = "console"
	// ConsolePrefix 控制台 SPA 的 URL 前缀，与 vite.config.ts 的 base 一致。
	ConsolePrefix = "/console/"
)

// apiPrefixes 这些前缀下的未知路径是 API 404，不是页面，不能回 index.html：
// 前端 axios 收到一段 HTML 会当成解析失败，比明确的 404 难排查得多。
var apiPrefixes = []string{"/api/", "/zjmf/", "/health", "/metrics", "/shop", "/templates/", "/uploads/"}

// IsStatic 这个路径是不是页面或静态资源（控制台 SPA、官网页面与资源），而不是 API。
//
// 给全局中间件用：限流、操作日志这类按"一次请求 = 一次业务调用"设计的东西，
// 不该把一个页面加载时的几十个 js/css 请求也算进去——控制台首屏就有五十多个
// chunk，按每秒 10 个令牌限流，登录页的脚本一半都是 429，登录按钮根本点不动。
func IsStatic(path string) bool {
	for _, pre := range apiPrefixes {
		if strings.HasPrefix(path, pre) || path == strings.TrimSuffix(pre, "/") {
			return false
		}
	}
	return true
}

// Available 二进制里有没有真的带上控制台产物。
func Available() bool {
	_, err := fs.Stat(embedded, consoleDir+"/index.html")
	return err == nil
}

// LogStartup 启动时报告内嵌情况，缺了要能一眼看出来。
func LogStartup() {
	if Available() {
		hlog.Infof("[web] 控制台已内嵌，/console/ 由本进程提供；官网页面由服务端渲染（internal/storefront）")
		if classicSPA != nil {
			if classicSPA.available() {
				hlog.Infof("[web] 经典版控制台已内嵌，/classic/ 由本进程提供（后台「控制台版本」可全站切换）")
			} else {
				hlog.Warnf("[web] 未内嵌经典版控制台：全站切到经典版不可用（打包时 make web-assets 会带上）")
			}
		}
		return
	}
	hlog.Warnf("[web] 未内嵌控制台产物：/console/ 回 404。生产构建请先 make web-assets；本地开发用 vite dev server")
}

// notFound 不是控制台、也没有别的路由认领的页面请求交给谁。由应用装配时设成官网的 404 页
// （带页头页脚，访客还能接着逛）；没设就是一个光秃秃的 404。
var notFound app.HandlerFunc

// SetNotFound 设置兜底的「页面不存在」处理器。
func SetNotFound(h app.HandlerFunc) { notFound = h }

// rootFile 站点根目录下的小文本文件（微信公众号「网页授权域名」的校验文件 MP_verify_xxx.txt 这类），
// 由应用装配时设置：name 是根目录下的文件名，ok=false 表示没有这个文件。
// 交付物只有一个可执行文件，站长没有「网站根目录」可以往里放文件，让他为此去改 nginx 就又回到了
// 「装完还要再折腾」（需求表 #4 微信 JSAPI）。
var rootFile func(ctx context.Context, name string) (body string, ok bool)

// SetRootFile 设置根目录小文件的提供者。
func SetRootFile(fn func(ctx context.Context, name string) (string, bool)) { rootFile = fn }

// entry 一个已加载进内存的文件。embed.FS 每次 ReadFile 都会拷贝一份，
// 几 MB 的 chunk 每个请求拷一次不划算；整个产物不到一百 MB，常驻内存即可。
type entry struct {
	data  []byte
	ctype string
	etag  string
}

var (
	cacheMu sync.RWMutex
	cache   = map[string]*entry{}
)

// load 按 embed 内路径读新控制台的文件并缓存；目录或不存在返回 nil。
func load(name string) *entry { return loadFrom(embedded, name) }

// loadFrom 从给定的内嵌目录读文件并缓存（缓存键是 embed 内路径：console/… 与 classic/… 不会撞）。
func loadFrom(fsys embed.FS, name string) *entry {
	cacheMu.RLock()
	e, ok := cache[name]
	cacheMu.RUnlock()
	if ok {
		return e
	}
	st, err := fs.Stat(fsys, name)
	if err != nil || st.IsDir() {
		return nil
	}
	data, err := fsys.ReadFile(name)
	if err != nil {
		return nil
	}
	e = &entry{data: data, ctype: contentType(name), etag: contentETag(data)}
	cacheMu.Lock()
	cache[name] = e
	cacheMu.Unlock()
	return e
}

// contentETag 按内容算的强 ETag（与 load 同一口径）。
func contentETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

// extraTypes Go 标准库 mime 内置表里没有、而前端产物里常见的类型。
var extraTypes = map[string]string{
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".ico":   "image/x-icon",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".map":   "application/json",
	".txt":   "text/plain; charset=utf-8",
	".md":    "text/markdown; charset=utf-8",
}

func contentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t, ok := extraTypes[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

// Handler 作为 Hertz 的 NoRoute 处理器：/console/*、/classic/* 是 SPA，其余是「页面不存在」。
func Handler() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		p := string(c.Path())
		for _, pre := range apiPrefixes {
			if strings.HasPrefix(p, pre) || p == strings.TrimSuffix(pre, "/") {
				c.AbortWithStatus(consts.StatusNotFound)
				return
			}
		}
		if m := string(c.Method()); m != consts.MethodGet && m != consts.MethodHead {
			c.AbortWithStatus(consts.StatusMethodNotAllowed)
			return
		}
		if p == "/console" {
			c.Redirect(consts.StatusMovedPermanently, []byte(ConsolePrefix))
			return
		}
		if strings.HasPrefix(p, ConsolePrefix) {
			rel := strings.TrimPrefix(p, ConsolePrefix)
			if classicSPA != nil && routeConsoleUI(ctx, c, UINew, rel) {
				return
			}
			serveConsole(ctx, c, rel)
			return
		}
		if classicSPA != nil {
			if p == strings.TrimSuffix(ClassicPrefix, "/") {
				c.Redirect(consts.StatusMovedPermanently, []byte(ClassicPrefix))
				return
			}
			if strings.HasPrefix(p, ClassicPrefix) {
				rel := strings.TrimPrefix(p, ClassicPrefix)
				if routeConsoleUI(ctx, c, UIClassic, rel) {
					return
				}
				classicSPA.serve(c, rel)
				return
			}
		}
		if rootFile != nil {
			if name := strings.TrimPrefix(p, "/"); name != "" && !strings.Contains(name, "/") {
				if body, ok := rootFile(ctx, name); ok {
					c.Response.Header.SetContentType("text/plain; charset=utf-8")
					c.Response.Header.Set("Cache-Control", "no-cache")
					c.SetBodyString(body)
					return
				}
			}
		}
		// 官网页面都是具体路由（见 sitecms.RegisterStorefrontRoutes），落到这里的就是不存在的地址
		if notFound != nil {
			notFound(ctx, c)
			return
		}
		c.AbortWithStatus(consts.StatusNotFound)
	}
}

// cleanRel 把 URL 路径清洗成 embed 内的相对路径；越界（..）与空串都返回 ""。
func cleanRel(rel string) string {
	rel = path.Clean("/" + rel)
	if rel == "/" {
		return ""
	}
	return strings.TrimPrefix(rel, "/")
}

// serveConsole 新控制台 SPA：真实文件直接给，其余一律回 index.html 交给前端路由。
func serveConsole(_ context.Context, c *app.RequestContext, rel string) {
	if !Available() {
		c.AbortWithStatus(consts.StatusNotFound)
		return
	}
	serveSPA(c, consoleDir, rel, load, nil)
}

// hashedDirs vite / Vben 产物里文件名带内容哈希的目录：可以永久缓存，找不到就是真没有。
// 经典版只有 assets/；新控制台（Vben）按扩展名分目录（js/ css/ svg/ webp/ …，名字是 <名>-<哈希>.<扩展名>）。
// tinymce/ novnc/ 这类原样拷进去的目录不在此列。
var hashedDirs = []string{"assets/", "js/", "jse/", "css/", "svg/", "webp/", "png/", "jpg/", "jpeg/", "gif/",
	"woff/", "woff2/", "ttf/", "otf/", "eot/"}

func isHashed(rel string) bool {
	for _, d := range hashedDirs {
		if strings.HasPrefix(rel, d) {
			return true
		}
	}
	return false
}

// serveSPA 一个 SPA 目录：真实文件直接给，其余一律回 index.html。page 不为 nil 时改写 index.html
// （经典版在这里注入切回新版的入口），改写结果不进缓存，ETag 按改写后的内容算。
func serveSPA(c *app.RequestContext, dir, rel string, ld func(string) *entry, page func(*app.RequestContext, *entry) *entry) {
	if rel = cleanRel(rel); rel != "" {
		if e := ld(dir + "/" + rel); e != nil {
			// 带内容哈希的产物可以永久缓存；其余（favicon、public/ 里的静态文件）走协商缓存。
			if isHashed(rel) {
				c.Response.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				c.Response.Header.Set("Cache-Control", "public, max-age=3600")
			}
			PageHeaders(c)
			write(c, e, ld(dir+"/"+rel+".gz"))
			return
		}
		// 带哈希的资源找不到就是真的没有（多半是升级后旧页面还在请求旧 chunk），
		// 回 index.html 只会让浏览器报一个更难懂的 MIME 错误。
		if isHashed(rel) {
			c.AbortWithStatus(consts.StatusNotFound)
			return
		}
	}
	index := ld(dir + "/index.html")
	if index == nil {
		c.AbortWithStatus(consts.StatusNotFound)
		return
	}
	if page != nil {
		index = page(c, index)
	}
	c.Response.Header.Set("Cache-Control", "no-cache")
	PageHeaders(c)
	write(c, index, nil)
}

// isFile rel 在 dir 下是不是一个真实文件（页面跳转只跳「页面」，静态资源照常给）。
func isFile(dir, rel string, ld func(string) *entry) bool {
	rel = cleanRel(rel)
	return rel != "" && ld(dir+"/"+rel) != nil
}

// PageHeaders 覆盖全局 secure 中间件对页面不合适的两项。
//
// 全局 CSP 是按 API/商店模板定的（default-src 'self'），而控制台要跑
// monaco 的 blob: worker、地图/支付等第三方脚本，官网有外链视频与字体，
// 直接套上去是白屏。以前这两块由 nginx 直出、根本没有 CSP，这里给的是
// 比"没有"严、比 API 松的一档。X-Frame-Options 放宽到同源：打印预览等
// 功能用同源 iframe。
func PageHeaders(c *app.RequestContext) {
	c.Response.Header.Set("Content-Security-Policy",
		"default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval' blob: https:; "+
			"style-src 'self' 'unsafe-inline' https:; img-src 'self' data: blob: https:; "+
			"font-src 'self' data: https:; connect-src 'self' https: wss: ws:; "+
			"worker-src 'self' blob:; media-src 'self' data: blob: https:; "+
			"frame-src 'self' https: blob:; object-src 'none'; base-uri 'self'")
	c.Response.Header.Set("X-Frame-Options", "SAMEORIGIN")
}

// write 发送文件：协商缓存（ETag）+ 单段 Range（官网视频拖进度条要用）
// + 预压缩（vite-plugin-compression 生成的 .gz 旁路文件，gz 为 nil 表示没有）。
//
// 预压缩优先于 nginx 的动态 gzip：几 MB 的 chunk 每次请求现压是纯浪费 CPU，
// 而且动态 gzip 会丢掉 Content-Length。带 Range 的请求不走 gz（偏移量对不上）。
func write(c *app.RequestContext, e, gz *entry) {
	c.Response.Header.Set("Accept-Ranges", "bytes")
	rng := string(c.Request.Header.Peek("Range"))
	body := e
	if gz != nil && rng == "" && strings.Contains(string(c.Request.Header.Peek("Accept-Encoding")), "gzip") {
		body = gz
		c.Response.Header.Set("Content-Encoding", "gzip")
	}
	c.Response.Header.Set("Vary", "Accept-Encoding")
	c.Response.Header.Set("ETag", body.etag)
	if inm := string(c.Request.Header.Peek("If-None-Match")); inm != "" && inm == body.etag {
		c.SetStatusCode(consts.StatusNotModified)
		return
	}
	c.Response.Header.SetContentType(e.ctype)
	if rng != "" {
		if start, end, ok := parseRange(rng, len(e.data)); ok {
			c.Response.Header.Set("Content-Range",
				"bytes "+strconv.Itoa(start)+"-"+strconv.Itoa(end)+"/"+strconv.Itoa(len(e.data)))
			c.SetStatusCode(consts.StatusPartialContent)
			c.Response.SetBodyRaw(e.data[start : end+1])
			return
		}
		c.Response.Header.Set("Content-Range", "bytes */"+strconv.Itoa(len(e.data)))
		c.SetStatusCode(consts.StatusRequestedRangeNotSatisfiable)
		return
	}
	c.SetStatusCode(consts.StatusOK)
	c.Response.SetBodyRaw(body.data)
}

// parseRange 只支持 "bytes=a-b" / "bytes=a-" / "bytes=-n" 单段；多段直接当没有 Range。
func parseRange(h string, size int) (start, end int, ok bool) {
	if !strings.HasPrefix(h, "bytes=") || size == 0 {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(h, "bytes=")
	if strings.Contains(spec, ",") {
		return 0, 0, false
	}
	a, b, found := strings.Cut(spec, "-")
	if !found {
		return 0, 0, false
	}
	switch {
	case a == "" && b != "":
		n, err := strconv.Atoi(b)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true
	case a != "":
		s, err := strconv.Atoi(a)
		if err != nil || s < 0 || s >= size {
			return 0, 0, false
		}
		e := size - 1
		if b != "" {
			if e, err = strconv.Atoi(b); err != nil || e < s {
				return 0, 0, false
			}
			if e >= size {
				e = size - 1
			}
		}
		return s, e, true
	}
	return 0, 0, false
}
