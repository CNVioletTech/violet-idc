package httpx

import (
	"context"
	"fmt"
	"net"
	"time"
)

// dnsTimeout 校验时的域名解析超时。
const dnsTimeout = 5 * time.Second

// ResolveHost 解析主机名并按出站黑名单校验，返回本次解析出的 IP 集合，
// 供调用方交给 GuardedClient 钉死连接目标（校验与发请求之间不再有第二次解析）。
//
// allowPrivate 为真时跳过网段判定，但**仍然解析**：放行内网不等于放弃
// "只连校验过的地址"这条约束。host 是字面 IP 时直接判定，不走 DNS。
func ResolveHost(ctx context.Context, host string, allowPrivate bool) ([]net.IP, error) {
	if host == "" {
		return nil, fmt.Errorf("httpx: 缺少主机名")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !allowPrivate && IsBlockedIP(ip) {
			return nil, fmt.Errorf("httpx: 目标 %s 是内网/保留地址，已拒绝", ip)
		}
		return []net.IP{ip}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(rctx, host)
	if err != nil {
		return nil, fmt.Errorf("httpx: 解析 %s 失败: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("httpx: %s 解析不到任何 IP", host)
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if !allowPrivate && IsBlockedIP(a.IP) {
			return nil, fmt.Errorf("httpx: %s 解析到内网/保留地址 %s，已拒绝", host, a.IP)
		}
		ips = append(ips, a.IP)
	}
	return ips, nil
}
