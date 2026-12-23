package utils

import (
	"net/url"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/licensecore"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// PublicBaseURL 按当前请求推导站点对外基址（scheme://host，无尾斜杠）。
//
// 协议优先取反代写入的 X-Forwarded-Proto：生产环境 TLS 在 nginx / CDN 终结，
// 后端看到的连接永远是明文，c.IsTLS() 只会说 http。这个头由 nginx 无条件覆写
// （见 deploy/docker/nginx-site.conf 的 $client_scheme），客户端伪造不到后端。
// 没有反代（本地直连）时才退回按连接判断。
func PublicBaseURL(c *app.RequestContext) string {
	host := strings.TrimSpace(string(c.Host()))
	if host == "" {
		return ""
	}
	return requestScheme(c) + "://" + host
}

// requestScheme 当前请求的对外协议（http / https），口径见 PublicBaseURL。
func requestScheme(c *app.RequestContext) string {
	if c == nil {
		return "https"
	}
	scheme := strings.ToLower(strings.TrimSpace(string(c.GetHeader("X-Forwarded-Proto"))))
	if scheme != "http" && scheme != "https" {
		if strings.EqualFold(string(c.URI().Scheme()), "https") {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return scheme
}

// PaymentReturnURL 付完款浏览器跳回来的地址（客户端传的），交给支付插件之前先清洗：只收 http / https 的完整地址，
// 只收可见的 ASCII 字符（浏览器地址栏里的本来就是），& 换成 %26。不合格的当没传，不影响付款，只是付完不自动跳回来。
// 自带前端传的地址最多一个参数，不受影响。
func PaymentReturnURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 1024 || strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return strings.ReplaceAll(raw, "&", "%26")
}

// PaymentNotifyURL 支付网关异步回调地址：{协议}://{本站域名}/api/v1/payments/{method}/notify。
//
// 路由见 internal/app/common_routes.go 的 payments/*/notify 一组。作为**兜底**
// 传给支付插件——插件配置里显式填写的 notify_url 优先。
//
// 域名取配置文件里的本站域名（APP_LICENSE_DOMAIN），**不取请求的 Host**：Host 是客户端写的，
// 反代（Docker 一键包的 nginx 是 default_server）会原样转进来，按它拼等于让登录客户决定回调发到哪
// （cr-1210 N2）。本站域名没配就给空串，插件那边两处都空会拒绝下单并说明要填什么，
// 不会建一张没有回调地址、付了钱也到不了账的单。协议仍按请求判断（只影响这一单自己）。
func PaymentNotifyURL(c *app.RequestContext, method string) string {
	method = strings.TrimSpace(strings.ToLower(method))
	if method == "" || globals.Cfg == nil {
		return ""
	}
	host := SiteDomainForNotify(globals.Cfg.License.Domain)
	if host == "" {
		return ""
	}
	if c != nil {
		// 本站域名从没人和实际对外域名核对过：这次付款请求是从别的域名来的，就提醒一句（仍不用 Host 拼）
		if reqHost := licensecore.NormalizeHost(string(c.Host())); reqHost != "" && reqHost != host {
			warnNotifyDomainMismatch(host, reqHost)
		}
	}
	return requestScheme(c) + "://" + host + "/api/v1/payments/" + method + "/notify"
}

// SiteDomainForNotify 配置文件里的本站域名（APP_LICENSE_DOMAIN）能不能拿来拼支付回调地址：去掉协议、路径、端口，
// 转小写后返回。通配（含 *，授权证书可以是 *.example.com）或写了多个域名（逗号、分号、空白隔开）拼不出能用的地址，
// 当没配，返回空串——插件会拒绝下单并说明要填什么，不会拼出 https://*.example.com/… 交给网关（cr-1210 pay-N2）。
func SiteDomainForNotify(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "*,; \t") {
		return ""
	}
	return licensecore.NormalizeHost(raw)
}

var (
	notifyMismatchMu     sync.Mutex
	notifyMismatchWarned = map[string]time.Time{}
)

// warnNotifyDomainMismatch 本站域名和付款请求实际访问的域名不一致时打一条告警日志，同一对域名一小时一次。
func warnNotifyDomainMismatch(siteHost, reqHost string) {
	key := siteHost + "|" + reqHost
	notifyMismatchMu.Lock()
	last, seen := notifyMismatchWarned[key]
	if seen && time.Since(last) < time.Hour {
		notifyMismatchMu.Unlock()
		return
	}
	notifyMismatchWarned[key] = time.Now()
	notifyMismatchMu.Unlock()
	hlog.Warnf("[支付回调] 回调地址按配置文件里的本站域名 %s 拼（APP_LICENSE_DOMAIN），这次付款请求却是从 %s 访问的。"+
		"如果 %s 不是本站对外访问的域名，网关回调会发错地方、付了钱不到账：请改 APP_LICENSE_DOMAIN，"+
		"或在支付插件里填「异步回调地址」。同一对域名一小时只提醒一次", siteHost, reqHost, siteHost)
}

// ExternalPluginNotifyURLMissing 外部支付插件（进程外 / WASM）拼不出回调地址时要拒绝下单（cr-1210 pay-N2）：
// 外部插件没有自己的回调地址配置项（契约：网关回调到本站 /api/v1/payments/<name>/notify），
// 带空地址建单，客户付了钱回调没地方去。返回给发起付款的人看的原因；地址拼得出来、或不是外部插件时返回空串。
func ExternalPluginNotifyURLMissing(method, notifyURL string) string {
	if strings.TrimSpace(notifyURL) != "" || !plugin.IsExternal(method) {
		return ""
	}
	title := method
	if p, ok := plugin.Get(method); ok && strings.TrimSpace(p.Manifest().Title) != "" {
		title = p.Manifest().Title
	}
	return title + "：没有异步回调地址，下不了单。外部支付插件的回调地址按本站域名拼，请管理员在配置文件" +
		"（smart.conf / backend.env）填 APP_LICENSE_DOMAIN=你的域名（不带 http:// 和端口）后重启"
}

// PaymentClient 付款请求里和设备、页面有关的几项：分产品的支付渠道（支付宝、微信）按它挑产品、下单。
//
//   - scene：前端带的设备场景，认不得或没带就按 User-Agent 推（plugin.ResolveScene）；
//   - clientIP：付款人 IP（微信 H5 必填），取 c.ClientIP()，只认受信任反代写的转发头；
//   - pageURL：发起付款的页面，网页授权完跳回这里。**只收本站地址**：它会被原样交给微信 / 支付宝当
//     授权回跳地址，收外站地址等于让本站替别人做一次跳转。授权回跳带回的 code / state 等参数一并去掉，
//     免得第二次授权时越叠越长。
func PaymentClient(c *app.RequestContext, scene, pageURL string) (resolvedScene, clientIP, cleanPageURL string) {
	if c == nil {
		return plugin.ResolveScene(scene, ""), "", ""
	}
	resolvedScene = plugin.ResolveScene(scene, string(c.UserAgent()))
	clientIP = strings.TrimSpace(c.ClientIP())
	cleanPageURL = sameSitePageURL(c, pageURL)
	return
}

// sameSitePageURL pageURL 是本站的 http(s) 绝对地址就去掉授权回跳参数后返回，否则返回空串。
func sameSitePageURL(c *app.RequestContext, pageURL string) string {
	raw := strings.TrimSpace(pageURL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	if !strings.EqualFold(u.Host, strings.TrimSpace(string(c.Host()))) {
		return ""
	}
	q := u.Query()
	for _, k := range []string{"code", "auth_code", "state", "scope", "app_id", "source"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.String()
}
