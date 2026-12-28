package plugin

import (
	"context"
	"net/http"
)

// WebConsoleProvider 可选能力：由平台代理的 WebSocket 控制台（noVNC）。
//
// 与 ConsoleProvider 的区别：那个返回一个浏览器能直接打开的 URL（渠道自带 noVNC
// 页面，魔方云就是），这个返回**上游 WebSocket 的连接目标**，由平台的
// 控制台代理（/api/v1/console/ws/:token）在服务端拨过去、把帧转给浏览器里的 noVNC。
//
// 为什么需要代理：PVE 的 vncwebsocket 要带 API Token 头，浏览器发不了自定义头，
// 也不能把 Token 交给浏览器；而且渠道地址通常在内网。代理让浏览器只见到平台自己的域名。
//
// 同时实现两个接口时平台优先用本接口。
type WebConsoleProvider interface {
	ConsoleTarget(ctx context.Context, ref ResourceRef) (*ConsoleTarget, error)
}

// ConsoleTarget 上游 WebSocket 连接目标。
type ConsoleTarget struct {
	URL          string      `json:"url"`                    // ws:// 或 wss://，含 query（票据等）
	Header       http.Header `json:"header,omitempty"`       // 拨号时附加的头（认证），不会下发给浏览器
	Subprotocols []string    `json:"subprotocols,omitempty"` // 上游要求的子协议，PVE 是 ["binary"]
	InsecureTLS  bool        `json:"insecure_tls,omitempty"` // 上游自签证书
	Password     string      `json:"password,omitempty"`     // VNC 鉴权口令（PVE = vncticket），一次性交给 noVNC
	Title        string      `json:"title,omitempty"`        // 页面标题
	TTLSeconds   int         `json:"ttl_seconds,omitempty"`  // 票据有效期，0=默认 60s
	// PageURL 渠道给的不是 WebSocket、是一个能直接打开的控制台网页（转售时上游的上游只给网页）。
	// 非空时平台原样把它交给用户打开，不做代理，其余字段不看。
	PageURL string `json:"page_url,omitempty"`
}
