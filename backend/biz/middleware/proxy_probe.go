package middleware

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
)

// ProxyTrustProbe 探测"前面挂了 CDN/负载均衡，但 nginx 没被告知它可信"的部署。
//
// 判据：请求的 X-Forwarded-For 里有两跳以上（形如 "客户端, CDN 节点"——是 nginx
// 用 $proxy_add_x_forwarded_for 把直连对端追加上去的），而 nginx 同时声明
// X-Proxy-Trusted: 0（直连对端不在 TRUSTED_PROXY_CIDRS 里）。这种情况下后端拿到的
// 客户端 IP 是 CDN 节点：登录限流把所有人算成一个人、审计/风控/在线列表全部失真，
// 而且没有任何报错。探针只计数、记最近一次样本，由管理端健康汇总展示成提醒。
//
// 直连客户端自己伪造一个 X-Forwarded-For 也会是两跳（"伪造值, 客户端"），
// 所以这只是提示，不是判定——名单配好后 X-Proxy-Trusted 变 1，提示自然消失。
func ProxyTrustProbe() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		xff := string(c.GetHeader("X-Forwarded-For"))
		if strings.Contains(xff, ",") && string(c.GetHeader("X-Proxy-Trusted")) != "1" {
			// 对端只认合法 IP：这个头是攻击者可控的，原文存进快照会被回显到管理端提示里
			peer := strings.TrimSpace(string(c.GetHeader("X-Real-IP")))
			if net.ParseIP(peer) == nil {
				peer = ""
			}
			// 后端自己配了可信网段（宝塔/单文件部署没有 Docker 版 nginx 来打 X-Proxy-Trusted 头）：
			// 直连对端已在名单里就不是问题（ClientIPFunc 会从 XFF 里取到真实客户端）
			if peer != "" && extraTrustedContains(peer) {
				c.Next(ctx)
				return
			}
			proxyProbe.record(strings.TrimSpace(xff), peer)
		}
		c.Next(ctx)
	}
}

var (
	extraTrustedMu    sync.RWMutex
	extraTrustedProxy []*net.IPNet
)

// SetExtraTrustedProxies 后端额外信任的代理网段（APP_SECURITY_TRUSTED_PROXY_CIDRS）。
func SetExtraTrustedProxies(nets []*net.IPNet) {
	extraTrustedMu.Lock()
	extraTrustedProxy = nets
	extraTrustedMu.Unlock()
}

func extraTrustedContains(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	extraTrustedMu.RLock()
	defer extraTrustedMu.RUnlock()
	for _, n := range extraTrustedProxy {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// ProxyProbeSnapshot 供健康汇总读取：最近 24 小时命中次数与最后一次样本。
type ProxyProbeSnapshot struct {
	Count     int64  `json:"count"`
	FirstSeen string `json:"first_seen"`
	LastSeen  string `json:"last_seen"`
	LastPeer  string `json:"last_peer"` // nginx 看到的直连对端（多半就是 CDN 回源节点）
	LastXFF   string `json:"last_xff"`
	// Peers 最近见过的不同对端（最多 10 个）：CDN 节点不止一个，只给最后一个客户填了也不够
	Peers []string `json:"peers"`
}

type proxyProbeState struct {
	mu        sync.Mutex
	count     int64
	firstSeen time.Time
	lastSeen  time.Time
	lastPeer  string
	lastXFF   string
	peers     []string
}

var proxyProbe proxyProbeState

func (p *proxyProbeState) record(xff, peer string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	// 24 小时滚动窗口：过期就重新计数，提示不会因为一次历史误报常驻
	if p.firstSeen.IsZero() || now.Sub(p.firstSeen) > 24*time.Hour {
		p.firstSeen = now
		p.count = 0
		p.lastPeer, p.lastXFF, p.peers = "", "", nil // 新窗口不带上一窗口的样本
	}
	p.count++
	p.lastSeen = now
	p.lastPeer = peer
	if peer != "" {
		seen := false
		for _, q := range p.peers {
			if q == peer {
				seen = true
				break
			}
		}
		if !seen {
			if len(p.peers) >= 10 {
				p.peers = p.peers[1:]
			}
			p.peers = append(p.peers, peer)
		}
	}
	if len(xff) > 200 {
		xff = xff[:200]
	}
	p.lastXFF = xff
}

// ProxyProbeRead 读取快照；窗口过期返回零值（提示消失）。
func ProxyProbeRead() ProxyProbeSnapshot {
	proxyProbe.mu.Lock()
	defer proxyProbe.mu.Unlock()
	if proxyProbe.firstSeen.IsZero() || time.Since(proxyProbe.firstSeen) > 24*time.Hour {
		return ProxyProbeSnapshot{}
	}
	return ProxyProbeSnapshot{
		Count:     proxyProbe.count,
		FirstSeen: proxyProbe.firstSeen.Format(time.RFC3339),
		LastSeen:  proxyProbe.lastSeen.Format(time.RFC3339),
		LastPeer:  proxyProbe.lastPeer,
		LastXFF:   proxyProbe.lastXFF,
		Peers:     append([]string{}, proxyProbe.peers...),
	}
}
