package utils

import (
	"strings"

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
