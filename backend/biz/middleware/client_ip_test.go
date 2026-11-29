package middleware

import (
	"net"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/network"
)

type fakeAddr struct{ s string }

func (a fakeAddr) Network() string { return "tcp" }
func (a fakeAddr) String() string  { return a.s }

// fakeConn 只实现 RemoteAddr；ClientIPFunc 不会碰其它方法。
type fakeConn struct {
	network.Conn
	addr net.Addr
}

func (f fakeConn) RemoteAddr() net.Addr { return f.addr }

func ipCtx(remote, xff, realIP string) *app.RequestContext {
	c := app.NewContext(0)
	c.SetConn(fakeConn{addr: fakeAddr{remote}})
	if xff != "" {
		c.Request.Header.Set("X-Forwarded-For", xff)
	}
	if realIP != "" {
		c.Request.Header.Set("X-Real-IP", realIP)
	}
	return c
}

func TestClientIPFunc(t *testing.T) {
	base := ParseCIDRList("127.0.0.0/8 10.0.0.0/8")
	withCDN := append(append([]*net.IPNet{}, base...), ParseCIDRList("203.0.113.0/24")...)

	cases := []struct {
		name, remote, xff, real, want string
		trusted                       []*net.IPNet
	}{
		// 外网直连：任何头都不看
		{"direct-spoof", "198.51.100.7:1234", "1.1.1.1", "1.1.1.1", "198.51.100.7", base},
		// 单跳 client → nginx → backend：XFF 只有客户端
		{"nginx-single-hop", "127.0.0.1:1", "198.51.100.7", "198.51.100.7", "198.51.100.7", base},
		// 客户端自带一个伪造头，nginx 追加真实对端：右起第一个不可信的是真实客户端
		{"nginx-spoofed-xff", "127.0.0.1:1", "1.1.1.1, 198.51.100.7", "198.51.100.7", "198.51.100.7", base},
		// CDN 在前但没配可信网段：只能取到回源节点（探针会提示）
		{"cdn-unconfigured", "127.0.0.1:1", "198.51.100.7, 203.0.113.9", "203.0.113.9", "203.0.113.9", base},
		// 配了 CDN 回源网段：跳过节点，取到真实客户端——这正是 hertz 自带实现做不到的
		{"cdn-configured", "127.0.0.1:1", "198.51.100.7, 203.0.113.9", "203.0.113.9", "198.51.100.7", withCDN},
		// 没有 XFF：退回 X-Real-IP
		{"real-ip-fallback", "127.0.0.1:1", "", "198.51.100.7", "198.51.100.7", base},
		// XFF 里塞了垃圾：从垃圾处截断，退回 X-Real-IP
		{"garbage-xff", "127.0.0.1:1", "garbage, 203.0.113.9", "203.0.113.9", "198.51.100.7", withCDN},
	}
	for _, tc := range cases {
		if tc.name == "garbage-xff" {
			tc.real = "198.51.100.7"
		}
		got := ClientIPFunc(tc.trusted)(ipCtx(tc.remote, tc.xff, tc.real))
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestParseCIDRListRejectsCatchAll(t *testing.T) {
	nets := ParseCIDRList("0.0.0.0/0, ::/0, 203.0.113.0/24, 198.51.100.5, not-an-ip")
	if len(nets) != 2 {
		t.Fatalf("应只保留两个合法且非全网的网段，得到 %d 个: %v", len(nets), nets)
	}
}
