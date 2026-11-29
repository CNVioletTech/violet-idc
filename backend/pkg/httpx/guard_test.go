package httpx

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

// 黑名单必须覆盖 net.IP.IsPrivate() 漏掉的那些段。
// 100.64.0.0/10 是重点：阿里云元数据服务 100.100.100.200 就在里面。
func TestIsBlockedIP_ReservedRanges(t *testing.T) {
	blocked := []string{
		"100.100.100.200",               // 阿里云元数据（RFC6598 CGNAT）
		"100.64.0.1", "100.127.255.254", // RFC6598 边界
		"169.254.169.254",        // AWS/GCP 元数据
		"127.0.0.1", "127.1.2.3", // 环回
		"10.0.0.5", "192.168.1.1", "172.16.0.9", "172.31.255.255", // RFC1918
		"0.0.0.0", "0.1.2.3", // 未指定 / 本网络
		"192.0.0.1", "192.0.0.192", // IETF 协议专用
		"198.18.0.1", "198.19.255.255", // 基准测试网段
		"224.0.0.1", "239.255.255.250", // 组播
		"240.0.0.1", "255.255.255.255", // 保留段 / 广播
		"::1",              // IPv6 环回
		"::",               // IPv6 未指定
		"fd00::1",          // ULA
		"fe80::1",          // 链路本地
		"ff02::1",          // IPv6 组播
		"::ffff:127.0.0.1", // IPv4-mapped 环回
		"::ffff:10.0.0.1",  // IPv4-mapped 私网
		"64:ff9b::7f00:1",  // NAT64 包裹的 127.0.0.1
		"2002:7f00:1::1",   // 6to4 包裹的 127.0.0.1
		"2001::1",          // Teredo
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("用例里的地址写错了: %s", s)
		}
		if !IsBlockedIP(ip) {
			t.Errorf("应当拦截却放行了: %s", s)
		}
	}
	if !IsBlockedIP(nil) {
		t.Error("nil 必须按不可达处理")
	}
}

// 公网地址不能被误伤。文档示例网段（198.51.100.0/24 等）本仓当公网 IP 用。
func TestIsBlockedIP_AllowsPublic(t *testing.T) {
	for _, s := range []string{
		"8.8.8.8", "1.1.1.1", "198.51.100.7", "203.0.113.9", "192.0.2.1",
		"100.63.255.255", "100.128.0.1", // 100.64/10 的两侧边界外
		"172.15.255.255", "172.32.0.1", // 172.16/12 的两侧边界外
		"2606:4700:4700::1111",
	} {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("用例里的地址写错了: %s", s)
		}
		if IsBlockedIP(ip) {
			t.Errorf("公网地址被误拦: %s", s)
		}
	}
}

// 钉住 IP 之后，域名解析结果不再参与连接：请求落在钉住的地址上，
// Host 头仍是原来的域名（虚拟主机寻址与 TLS SNI 因此不受影响）。
func TestSafeTransport_DialsPinnedIPAndKeepsHost(t *testing.T) {
	var gotHost atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost.Store(r.Host)
		w.WriteHeader(204)
	}))
	defer srv.Close()

	_, port, _ := net.SplitHostPort(mustURL(t, srv.URL).Host)
	// 域名不可解析（.invalid 是保留 TLD）：能连上就证明连接完全走的是钉住的 IP
	target := "http://rebind.invalid:" + port + "/hook"

	client := &http.Client{Timeout: 3 * time.Second, Transport: SafeTransport([]net.IP{net.ParseIP("127.0.0.1")})}
	defer client.CloseIdleConnections()
	resp, err := client.Get(target)
	if err != nil {
		t.Fatalf("钉住的 IP 应当连得上: %v", err)
	}
	resp.Body.Close()
	if h, _ := gotHost.Load().(string); h != "rebind.invalid:"+port {
		t.Errorf("Host 头被改写了: %q", h)
	}
}

// 这是 DNS rebinding 的核心断言：URL 指向本机，但校验时通过的 IP 是别的地址，
// 连接必须落到后者——本地服务一次都不能被命中。
func TestSafeTransport_IgnoresURLHostWhenPinnedElsewhere(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	client := &http.Client{Transport: SafeTransport([]net.IP{net.ParseIP("203.0.113.9")})}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("连接不该成功：钉住的 IP 不是这个服务器")
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("本地服务被命中 %d 次，IP 钉死没有生效", n)
	}
}

// 没有任何 IP 通过校验时是 fail-closed，不是"不限制"。
func TestSafeTransport_EmptyAllowListRejects(t *testing.T) {
	client := &http.Client{Timeout: time.Second, Transport: SafeTransport(nil)}
	if _, err := client.Get("http://198.51.100.7:9000/"); err == nil {
		t.Fatal("空白名单必须拒绝所有连接")
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("解析 %s: %v", raw, err)
	}
	return u
}
