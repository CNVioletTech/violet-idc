package utils

import (
	"net/url"
	"strings"

	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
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
	scheme := strings.ToLower(strings.TrimSpace(string(c.GetHeader("X-Forwarded-Proto"))))
	if scheme != "http" && scheme != "https" {
		if strings.EqualFold(string(c.URI().Scheme()), "https") {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return scheme + "://" + host
}

// PaymentNotifyURL 支付网关异步回调地址：{站点基址}/api/v1/payments/{method}/notify。
//
// 路由见 internal/app/common_routes.go 的 payments/*/notify 一组。作为**兜底**
// 传给支付插件——插件配置里显式填写的 notify_url 优先；两处都空的话，
// 网关收不到回调地址，用户付完钱订单永远停在待支付，且后台没有任何报错。
func PaymentNotifyURL(c *app.RequestContext, method string) string {
	base := PublicBaseURL(c)
	method = strings.TrimSpace(strings.ToLower(method))
	if base == "" || method == "" {
		return ""
	}
	return base + "/api/v1/payments/" + method + "/notify"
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
