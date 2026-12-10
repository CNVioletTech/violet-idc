package netguard

import (
	"crypto/tls"
	"net/http"
	"sync"

	"Printf/backend_template/pkg/httpx"
)

// 开通插件出站请求共用的传输层：拨号阶段检查目标 IP（安全检查第 3 条的另一半）。
//
// 写入侧（保存插件配置 / 接入点、测试未保存的配置）的 ValidatePluginConfigURLs 只在那一刻解析一次；
// 之后插件自己发请求时 Transport 会再解析一次，域名的 A 记录在两次之间换成 127.0.0.1 / 内网地址
// （DNS rebinding）就能绕过去，「测试连接」还会把内网的响应带回来。这里在真正 connect 的那一刻
// 再判一次，解析出什么就判什么。放行开关和写入侧同一个：APP_PLUGIN_ALLOW_PRIVATE_URL。
//
// 两个共享实例（证书校验开 / 关各一个），保留连接池：插件以前用的是 http.DefaultTransport，
// 每次新建 Transport 等于每个请求都重新握手。

var pluginGuard = httpx.DialGuard{
	Allow:   func() bool { return EnvTrue(AllowPrivatePluginURLEnv) },
	Subject: "开通插件",
	Hint:    "自建内网部署可设 " + AllowPrivatePluginURLEnv + "=true 放行",
}

var (
	pluginTransportOnce     sync.Once
	pluginTransport         *http.Transport
	pluginTransportSkipOnce sync.Once
	pluginTransportSkip     *http.Transport
)

// PluginTransport 开通插件默认的传输层（校验证书）。
func PluginTransport() http.RoundTripper {
	pluginTransportOnce.Do(func() { pluginTransport = pluginGuard.Transport(nil) })
	return pluginTransport
}

// PluginTransportInsecure 开通插件「跳过证书校验」时用的传输层（自签证书的 PVE 等，管理员显式开启）。
func PluginTransportInsecure() http.RoundTripper {
	pluginTransportSkipOnce.Do(func() {
		pluginTransportSkip = pluginGuard.Transport(&tls.Config{InsecureSkipVerify: true}) //nolint:gosec // 管理员显式开启
	})
	return pluginTransportSkip
}
