package httpx

// 出站请求的 SSRF 防护：目标 IP 判定 + 把校验过的 IP「钉死」到连接上。
//
// 为什么判定不能用 net.IP.IsPrivate()：标准库那一套只覆盖 RFC1918
// （10/8、172.16/12、192.168/16）加环回/链路本地，**不含 RFC6598 的
// 100.64.0.0/10**。而阿里云的实例元数据服务就在 100.100.100.200 —— 它既不是
// RFC1918 也不是 169.254.169.254，用 IsPrivate() 判定的校验会原样放行，
// 一个填进后台的回调地址就能读走 RAM role 的临时凭据。
// 同类的还有 192.0.0.0/24（IETF 协议保留，含 192.0.0.192 等特殊地址）、
// 198.18.0.0/15（基准测试网段，很多机房拿它做内部互联）、240.0.0.0/4
// （保留段，含 255.255.255.255 广播）、组播段，以及 IPv6 侧能把 IPv4 地址
// 「夹带」进去的 64:ff9b::/96（NAT64）与 2002::/16（6to4）。
// 所以这里用**显式 CIDR 黑名单**，加一段就是加一行，不依赖标准库的口径。
//
// 为什么还要钉 IP：校验和真正发请求是两次独立的 DNS 解析（TOCTOU）。
// 攻击者把域名的 TTL 设成 0，第一次解析返回一个公网 IP 骗过校验，
// 第二次（http.Transport 自己解析）返回 127.0.0.1 —— 这就是 DNS rebinding，
// 校验形同虚设。SafeTransport 让连接只能落到**校验时解析出来的那几个 IP** 上，
// Host 头仍是原域名（TLS SNI/证书校验也照旧），第二次解析根本不发生。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

// blockedCIDRs 禁止出站访问的网段。
//
// 注意**没有**收 192.0.2.0/24 / 198.51.100.0/24 / 203.0.113.0/24 这三个
// 文档示例网段：它们在公网上不可路由，拦不拦都没有安全含义，
// 而本仓的测试正是拿它们当"合法公网地址"用的。
var blockedCIDRs = []string{
	// ---- IPv4 ----
	"0.0.0.0/8",      // 本网络（含未指定地址 0.0.0.0）
	"10.0.0.0/8",     // RFC1918 私有
	"100.64.0.0/10",  // RFC6598 运营商级 NAT —— 阿里云元数据 100.100.100.200 在这里
	"127.0.0.0/8",    // 环回
	"169.254.0.0/16", // 链路本地 —— 云元数据 169.254.169.254
	"172.16.0.0/12",  // RFC1918 私有
	"192.0.0.0/24",   // IETF 协议专用
	"192.168.0.0/16", // RFC1918 私有
	"198.18.0.0/15",  // 基准测试网段
	"224.0.0.0/4",    // 组播
	"240.0.0.0/4",    // 保留段（含 255.255.255.255 广播）
	// ---- IPv6 ----
	"::/128",         // 未指定
	"::1/128",        // 环回
	"64:ff9b::/96",   // NAT64：低 32 位就是一个 IPv4 地址，能把内网目标夹带进来
	"64:ff9b:1::/48", // 本地使用的 NAT64
	"100::/64",       // 丢弃前缀
	"2001::/32",      // Teredo 隧道（隧道出口可达内网）
	"2001:10::/28",   // ORCHID（已弃用）
	"2001:20::/28",   // ORCHIDv2
	"2002::/16",      // 6to4：地址里嵌着一个 IPv4 地址
	"fc00::/7",       // 唯一本地地址（ULA）
	"fe80::/10",      // 链路本地
	"ff00::/8",       // 组播
}

// blockedNets 是 blockedCIDRs 解析后的结果，进程启动时构造一次。
var blockedNets = func() []*net.IPNet {
	nets := make([]*net.IPNet, 0, len(blockedCIDRs))
	for _, c := range blockedCIDRs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			// 常量表写错了，这是编码错误而不是运行时状况：早崩早发现，
			// 总好过带着一个静默失效的黑名单条目上线。
			panic("httpx: 非法的 CIDR " + c + ": " + err.Error())
		}
		nets = append(nets, n)
	}
	return nets
}()

// IsBlockedIP 判断一个 IP 是否属于禁止出站访问的网段。
//
// IPv4-mapped IPv6（::ffff:127.0.0.1）先被 To4() 归一成 IPv4 再判，
// 否则"写成 IPv6 形式的环回地址"就能绕过整张 IPv4 黑名单。
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true // 解析不出地址一律按不可达处理（fail-closed）
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	for _, n := range blockedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// dialTimeout 单个 IP 的连接超时。多个 IP 时逐个尝试，总耗时受调用方的
// Client.Timeout / ctx 约束。
const dialTimeout = 10 * time.Second

// SafeTransport 返回一个只允许连到 allowed 里那些 IP 的 http.Transport。
//
// 请求 URL、Host 头、TLS SNI 全部保持原样（仍是域名），只有**最后一跳的
// 目的地址**被替换成校验时解析出的 IP —— 这样证书校验、虚拟主机寻址都不受影响，
// 但 Transport 不会再自己去解析一次域名，rebinding 无从下手。
//
// allowed 为空时任何连接都被拒绝：这不是"不限制"，而是"没有任何地址通过校验"。
func SafeTransport(allowed []net.IP) *http.Transport {
	pinned := make([]net.IP, 0, len(allowed))
	for _, ip := range allowed {
		if ip == nil {
			continue
		}
		cp := make(net.IP, len(ip))
		copy(cp, ip)
		pinned = append(pinned, cp)
	}

	base := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// 关掉代理（默认 Transport 会读 HTTP_PROXY/HTTPS_PROXY）。
	//
	// 走代理时 DialContext 连的是**代理**，目标主机名原样写进 CONNECT/请求行，
	// 由代理自己去解析——钉死的 IP 一个字节都用不上，SSRF 防护整个失效。
	// 代价是需要出网代理的部署里，这些受保护的出站调用连不出去；
	// 那种环境应当在代理侧做目标白名单，而不是让本进程带着一个假的防护上线。
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if len(pinned) == 0 {
			return nil, fmt.Errorf("httpx: 没有通过校验的目标地址，拒绝连接")
		}
		var lastErr error
		for _, ip := range pinned {
			// 这里**不**再判一次 IsBlockedIP：是否允许内网目标是调用方的策略
			// （自建部署可以显式放行），本函数只负责"不许连到校验之外的地址"。
			// 在这里硬判会把放行开关变成摆设。
			conn, err := base.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("httpx: 无可用目标地址")
		}
		return nil, lastErr
	}
	return tr
}

// GuardedClient 组装一个"IP 已钉死 + 不跟随重定向"的客户端。
//
// 两件事必须同时做：只钉 IP 不禁重定向的话，一个 302 就会带着请求跳到
// 一个全新的、未经校验的地址（新地址走的是新连接，钉的是旧 IP，等于没钉）。
//
// 用完请调用 CloseIdleConnections()：每次校验都会造一个新 Transport，
// 不回收的话空闲连接会一直挂着。
func GuardedClient(timeout time.Duration, allowed []net.IP) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     SafeTransport(allowed),
		CheckRedirect: NoRedirect,
	}
}
