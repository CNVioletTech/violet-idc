package middleware

import (
	"net"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ClientIPFunc 客户端 IP 判定，替代 hertz 自带的 app.ClientIPWithOption。
//
// 自带那份的取头顺序是"按 RemoteIPHeaders 依次取第一个能用的"，而它对只含一个 IP 的头
// （X-Real-IP）会在循环第一轮无条件判定可用并返回，**不查可信网段**。nginx 把 X-Real-IP
// 覆写成直连对端——前面挂了 CDN 时就是回源节点——于是无论把多少回源网段填进
// APP_SECURITY_TRUSTED_PROXY_CIDRS，客户端 IP 永远是 CDN 节点，登录限流（按 IP 分桶）、
// 同 IP 注册上限、审计 IP 全按节点算，同一节点后面的所有真实用户共用一个限流桶。
//
// 这里的规则：
//  1. 直连对端不在可信网段 → 直接用对端地址，任何头都不看（外网直连伪造头无效）；
//  2. 对端可信 → 从 X-Forwarded-For 最右往左走，跳过所有可信代理，第一个不可信的就是客户端
//     （nginx 用 $proxy_add_x_forwarded_for 追加对端，CDN 在它左边追加真实客户端）；
//  3. 没有 XFF（或全是可信项）→ 退回 X-Real-IP（nginx 覆写的直连对端）；
//  4. 再没有 → 对端地址。
//
// unix socket 对端按环回处理。
func ClientIPFunc(trusted []*net.IPNet) app.ClientIP {
	inTrusted := func(ip net.IP) bool {
		if ip == nil {
			return false
		}
		for _, n := range trusted {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	return func(c *app.RequestContext) string {
		var peer net.IP
		peerStr := ""
		if addr := c.RemoteAddr(); addr != nil {
			if strings.HasPrefix(addr.Network(), "unix") {
				peer = net.IPv4(127, 0, 0, 1)
				peerStr = "127.0.0.1"
			} else if h, _, err := net.SplitHostPort(strings.TrimSpace(addr.String())); err == nil {
				peer = net.ParseIP(h)
				peerStr = h
			}
		}
		if !inTrusted(peer) {
			return peerStr
		}
		if xff := string(c.Request.Header.Peek("X-Forwarded-For")); xff != "" {
			items := strings.Split(xff, ",")
			for i := len(items) - 1; i >= 0; i-- {
				s := strings.TrimSpace(items[i])
				ip := net.ParseIP(s)
				if ip == nil {
					break // 头被塞了非 IP 的东西：从这里往左都不可信
				}
				if !inTrusted(ip) {
					return s
				}
				if i == 0 {
					return s // 全链路都是可信代理（内网压测）：最左的就是源
				}
			}
		}
		if xr := strings.TrimSpace(string(c.Request.Header.Peek("X-Real-IP"))); xr != "" && net.ParseIP(xr) != nil {
			return xr
		}
		return peerStr
	}
}

// ParseCIDRList 解析空格/逗号分隔的网段列表；裸 IP 当 /32（IPv6 /128）。
//
// 非法项跳过并打警告；**拒绝 0.0.0.0/0 与 ::/0**：运维图省事填个 /0 就把全网当可信代理，
// 等于退回 hertz 不安全的默认值（无条件采信客户端自带的 X-Forwarded-For）。
func ParseCIDRList(s string) []*net.IPNet {
	var out []*net.IPNet
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == '\n' || r == '\t' }) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if !strings.Contains(tok, "/") {
			if ip := net.ParseIP(tok); ip != nil {
				if ip.To4() != nil {
					tok += "/32"
				} else {
					tok += "/128"
				}
			}
		}
		_, n, err := net.ParseCIDR(tok)
		if err != nil {
			hlog.Warnf("[PROXY] 可信代理网段 %q 不是合法的 IP 或 CIDR，已忽略", tok)
			continue
		}
		if ones, _ := n.Mask.Size(); ones == 0 {
			hlog.Warnf("[PROXY] 可信代理网段 %q 覆盖全网，已拒绝：这会让任何客户端伪造的 X-Forwarded-For 生效", tok)
			continue
		}
		out = append(out, n)
	}
	return out
}
