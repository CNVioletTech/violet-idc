package httpx

// 拨号阶段的内网拦截：在**真正建立 TCP 连接的那一刻**检查目标 IP。
//
// 和 SafeTransport（先解析校验、再把校验过的 IP 钉到连接上）是同一个目的的另一种做法：
// 这里不预先解析，而是用 net.Dialer.Control 在 connect() 之前看一眼这次要连的地址——
// 那已经是解析之后的 IP，Transport 自己解析出什么就检查什么，所以 DNS rebinding
// （校验时解析到公网、发请求时解析到 127.0.0.1）没有空子可钻；302 已由调用方的
// NoRedirect 禁掉，即使放开，新连接也一样要过这一道。
//
// 为什么开通插件用这个而不是 SafeTransport：插件有七八个，各自拼 URL、各自发请求，
// 没有一个统一的「先校验再发」的入口可以拿到要钉的 IP；而它们都只需要一个
// http.RoundTripper。换成这个传输层，插件代码不用动请求逻辑。

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"syscall"
	"time"
)

// BlockedDialError 拨号阶段拦下的内网 / 保留地址。
type BlockedDialError struct {
	Addr    string // 被拦的地址（IP:端口，或代理前就认出来的字面 IP）
	Hint    string // 怎么放行（调用方给的提示，比如环境变量名）
	Subject string // 谁不允许（「开通插件」……）
}

func (e *BlockedDialError) Error() string {
	subj := e.Subject
	if subj == "" {
		subj = "出站请求"
	}
	msg := fmt.Sprintf("%s不允许连接内网 / 保留地址 %s", subj, e.Addr)
	if e.Hint != "" {
		msg += "（" + e.Hint + "）"
	}
	return msg
}

// DialGuard 拨号阶段内网拦截的策略。
type DialGuard struct {
	// Allow 返回 true 时放行内网（自建内网部署的开关）。每次拨号都调用，开关改了马上生效。nil = 从不放行。
	Allow func() bool
	// Subject / Hint 写进 BlockedDialError 的文案。
	Subject string
	Hint    string
	// Proxy 选代理；nil = http.ProxyFromEnvironment（认 HTTP_PROXY / HTTPS_PROXY / NO_PROXY）。测试注入用。
	Proxy func(*http.Request) (*url.URL, error)
}

func (g DialGuard) allowed() bool { return g.Allow != nil && g.Allow() }

func (g DialGuard) blocked(addr string) error {
	return &BlockedDialError{Addr: addr, Hint: g.Hint, Subject: g.Subject}
}

// control net.Dialer.Control：address 是这次 connect 的目标（已解析的 IP:端口）。
func (g DialGuard) control(_, address string, _ syscall.RawConn) error {
	if g.allowed() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return g.blocked(address)
	}
	// 带 zone 的 IPv6（fe80::1%en0）ParseIP 解析不了，IsBlockedIP(nil) 按拦截处理（fail-closed）
	if IsBlockedIP(net.ParseIP(host)) {
		return g.blocked(address)
	}
	return nil
}

// Transport 返回一个拨号阶段检查目标 IP 的 http.Transport（其余设置同 http.DefaultTransport）。
// tlsConf 为 nil 用默认的证书校验。
//
// 代理：照旧认 HTTP_PROXY / HTTPS_PROXY / NO_PROXY（和以前用 DefaultTransport 时一样，不让需要出网代理的部署断掉）。
// 走代理时本进程只连代理（运维配的，放行），目标主机由代理去解析，拨号阶段的检查用不上——
// 目标是字面内网 IP 的在交给代理之前就拦下；主机名只能由写入侧校验和代理自己的目标白名单把关。
func (g DialGuard) Transport(tlsConf *tls.Config) *http.Transport {
	guarded := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: g.control}
	plain := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	var proxies sync.Map // 代理地址 host:port → struct{}

	tr := http.DefaultTransport.(*http.Transport).Clone()
	if tlsConf != nil {
		tr.TLSClientConfig = tlsConf
	}
	pick := g.Proxy
	if pick == nil {
		pick = http.ProxyFromEnvironment
	}
	tr.Proxy = func(req *http.Request) (*url.URL, error) {
		u, err := pick(req)
		if err != nil || u == nil {
			return u, err
		}
		if !g.allowed() {
			if ip := net.ParseIP(req.URL.Hostname()); ip != nil && IsBlockedIP(ip) {
				return nil, g.blocked(ip.String())
			}
		}
		proxies.Store(proxyAddr(u), struct{}{})
		return u, nil
	}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if _, ok := proxies.Load(addr); ok {
			return plain.DialContext(ctx, network, addr)
		}
		return guarded.DialContext(ctx, network, addr)
	}
	return tr
}

// proxyAddr 代理 URL 对应的拨号地址（Transport 连代理时传给 DialContext 的就是它）。
func proxyAddr(u *url.URL) string {
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}
