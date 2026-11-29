package webassets

// 新版 / 经典版控制台的全站切换（经典版只有商业版带，见 classic.go；社区版构建里 classicSPA 为 nil，
// 这里的逻辑一行都不会走到）。
//
// 生效顺序：本浏览器的选择（Cookie smart_console_ui，带 ?ui=new|classic 设置，?ui=auto 清掉）
// → 全站设置（后台「控制台版本」，存 config 表 console.ui）→ 新版。
// 只跳「页面」：/console/ 下不是真实文件的路径在经典版生效时 302 到 /classic/ 同一路径（查询串原样带上），
// 反过来也一样；静态资源各给各的，正在加载的页面不会因为切换被打断。

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

const (
	// UINew / UIClassic 控制台版本取值（config 表 console.ui、Cookie、?ui= 参数都用这两个词）。
	UINew     = "new"
	UIClassic = "classic"
	// ClassicPrefix 经典版控制台的 URL 前缀（经典版构建时 vite build --base /classic/）。
	ClassicPrefix = "/classic/"
	// UICookie 本浏览器的控制台选择。只有服务端读，HttpOnly。
	UICookie = "smart_console_ui"
	// SwitchPagePath 新控制台里「控制台版本」开关所在的页面（前端路由 /sys/console-ui）。
	SwitchPagePath = ConsolePrefix + "sys/console-ui"
)

// spaServer 一套额外内嵌的控制台（目前只有经典版）。
type spaServer interface {
	available() bool
	serve(c *app.RequestContext, rel string)
	hasFile(rel string) bool
}

// classicSPA 经典版控制台；社区版构建里为 nil。
var classicSPA spaServer

// siteUI 全站设置的读取函数，由应用装配时设置（internal/app/console_ui_pro.go）；没设 = 新版。
var siteUI func(ctx context.Context) string

// SetSiteUIResolver 设置全站控制台版本的读取函数。
func SetSiteUIResolver(f func(ctx context.Context) string) { siteUI = f }

// ClassicAvailable 这个二进制里有没有可用的经典版控制台。
func ClassicAvailable() bool { return classicSPA != nil && classicSPA.available() }

// SiteUI 全站设置（不看本浏览器的选择）。经典版不可用时恒为新版。
func SiteUI(ctx context.Context) string {
	if !ClassicAvailable() || siteUI == nil {
		return UINew
	}
	if siteUI(ctx) == UIClassic {
		return UIClassic
	}
	return UINew
}

// BrowserUI 本浏览器的选择（Cookie），没选过返回空串。
func BrowserUI(c *app.RequestContext) string {
	if v := string(c.Cookie(UICookie)); v == UINew || v == UIClassic {
		return v
	}
	return ""
}

// CurrentUI 这个请求实际用哪套控制台。
func CurrentUI(ctx context.Context, c *app.RequestContext) string {
	if !ClassicAvailable() {
		return UINew
	}
	if v := BrowserUI(c); v != "" {
		return v
	}
	return SiteUI(ctx)
}

// UIPrefix 某套控制台的 URL 前缀。
func UIPrefix(ui string) string {
	if ui == UIClassic {
		return ClassicPrefix
	}
	return ConsolePrefix
}

// ClearUICookie 清掉本浏览器的选择（全站切换后调用：切换的人应当马上看到全站设置的效果）。
func ClearUICookie(c *app.RequestContext) {
	c.SetCookie(UICookie, "", -1, "/", "", protocol.CookieSameSiteLaxMode, false, true)
}

func setUICookie(c *app.RequestContext, v string) {
	c.SetCookie(UICookie, v, int((180 * 24 * time.Hour).Seconds()), "/", "", protocol.CookieSameSiteLaxMode, false, true)
}

// routeConsoleUI served 这次请求落在哪套控制台上。返回 true 表示已经处理（跳转了）。
func routeConsoleUI(ctx context.Context, c *app.RequestContext, served, rel string) bool {
	if !ClassicAvailable() {
		return false
	}
	query := string(c.Request.URI().QueryString())
	if q, err := url.ParseQuery(query); err == nil && q.Has("ui") {
		switch q.Get("ui") {
		case UINew, UIClassic:
			setUICookie(c, q.Get("ui"))
		case "auto":
			ClearUICookie(c)
		}
		q.Del("ui")
		target := UIPrefix(served) + strings.TrimPrefix(cleanRel(rel), "/")
		if enc := q.Encode(); enc != "" {
			target += "?" + enc
		}
		c.Redirect(consts.StatusFound, []byte(target))
		return true
	}
	if rel != "" && served == UINew && isFile(consoleDir, rel, load) {
		return false
	}
	if rel != "" && served == UIClassic && classicSPA.hasFile(rel) {
		return false
	}
	want := CurrentUI(ctx, c)
	if want == served {
		return false
	}
	target := UIPrefix(want) + cleanRel(rel)
	if query != "" {
		target += "?" + query
	}
	c.Response.Header.Set("Cache-Control", "no-store")
	c.Redirect(consts.StatusFound, []byte(target))
	return true
}
