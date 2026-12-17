package webassets

// 经典版控制台（/classic/）拿掉以后留下的旧地址处理。
//
// 2.6.2.0 及以前商业版带两套控制台：新版 /console/ 和经典版 /classic/（基于买来的 EleAdmin 模板，
// 不能开源），管理员可以全站切换，某个浏览器还能用 ?ui=new|classic 临时换。2.6.3.0 起只剩 /console/：
//
//   - 旧书签、旧邮件里的 /classic/…（含后台入口 /classic/e/<入口码>）跳到 /console/ 下的同一路径，
//     查询串原样带上（只去掉已经没用的 ui 参数）；
//   - 原来的「控制台版本」页 /console/sys/console-ui 跳到 /console/；
//   - 跳的时候顺手清掉浏览器里记着选择的 Cookie smart_console_ui（只有服务端读它，留着也不起作用）。
//
// 全站设置（config 表 console.ui）在升级迁移时删掉，见 internal/globals/migrate.go。

import (
	"net/url"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

const (
	// legacyClassicPrefix 经典版控制台原来的 URL 前缀。
	legacyClassicPrefix = "/classic/"
	// legacyUICookie 原来记「本浏览器用哪套控制台」的 Cookie。
	legacyUICookie = "smart_console_ui"
)

// clearLegacyUICookie 让浏览器删掉旧的控制台选择。
func clearLegacyUICookie(c *app.RequestContext) {
	c.SetCookie(legacyUICookie, "", -1, "/", "", protocol.CookieSameSiteLaxMode, false, true)
}

// redirectClassic 旧的经典版地址跳到 /console/ 下同一路径。返回 true 表示已经处理。
func redirectClassic(c *app.RequestContext, p string) bool {
	if p != strings.TrimSuffix(legacyClassicPrefix, "/") && !strings.HasPrefix(p, legacyClassicPrefix) {
		return false
	}
	rel := cleanRel(strings.TrimPrefix(strings.TrimPrefix(p, strings.TrimSuffix(legacyClassicPrefix, "/")), "/"))
	// 经典版自己的静态资源（/classic/assets/x.js 这类带哈希的文件）在新控制台里没有对应物：
	// 回 404，不要跳过去再让浏览器拿到一张 HTML。
	if isHashed(rel) {
		c.AbortWithStatus(consts.StatusNotFound)
		return true
	}
	if rel == legacySwitchPage {
		rel = "" // 经典版里「切换到新版控制台」指向的那一页也没有了，直接回首页
	}
	target := ConsolePrefix + rel
	if q := stripUIParam(string(c.Request.URI().QueryString())); q != "" {
		target += "?" + q
	}
	clearLegacyUICookie(c)
	c.Response.Header.Set("Cache-Control", "no-store")
	c.Redirect(consts.StatusFound, []byte(target))
	return true
}

// legacySwitchPage 原来「控制台版本」开关所在的页面（前端路由 /sys/console-ui），页面已经删了。
const legacySwitchPage = "sys/console-ui"

// redirectSwitchPage 旧的「控制台版本」页跳到控制台首页（否则落进前端的 404）。返回 true 表示已经处理。
func redirectSwitchPage(c *app.RequestContext, rel string) bool {
	if cleanRel(rel) != legacySwitchPage {
		return false
	}
	clearLegacyUICookie(c)
	c.Response.Header.Set("Cache-Control", "no-store")
	c.Redirect(consts.StatusFound, []byte(ConsolePrefix))
	return true
}

// stripUIParam 去掉查询串里的 ui 参数（原来用来临时换控制台），其余原样（解析不了就整串原样返回）。
func stripUIParam(query string) string {
	if query == "" {
		return ""
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return query
	}
	if !q.Has("ui") {
		return query
	}
	q.Del("ui")
	return q.Encode()
}
