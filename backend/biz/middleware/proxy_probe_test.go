package middleware

import (
	"context"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestProxyTrustProbe(t *testing.T) {
	proxyProbe = proxyProbeState{}
	fire := func(xff, trusted string) {
		c := app.NewContext(0)
		c.Request.Header.SetMethod("GET")
		c.Request.SetRequestURI("/api/v1/products")
		if xff != "" {
			c.Request.Header.Set("X-Forwarded-For", xff)
		}
		c.Request.Header.Set("X-Real-IP", "192.0.2.133")
		if trusted != "" {
			c.Request.Header.Set("X-Proxy-Trusted", trusted)
		}
		c.SetHandlers(app.HandlersChain{ProxyTrustProbe(), func(context.Context, *app.RequestContext) {}})
		c.Next(context.Background())
	}
	fire("1.2.3.4", "0")                 // 单跳：直连客户端，不算
	fire("1.2.3.4, 192.0.2.133", "1") // 两跳但 nginx 已信任：不算
	if s := ProxyProbeRead(); s.Count != 0 {
		t.Fatalf("不该计数: %+v", s)
	}
	fire("1.2.3.4, 192.0.2.133", "0")
	fire("5.6.7.8, 192.0.2.145", "")
	s := ProxyProbeRead()
	if s.Count != 2 || s.LastPeer != "192.0.2.133" || s.LastXFF != "5.6.7.8, 192.0.2.145" || s.LastSeen == "" {
		t.Fatalf("应记 2 次并保留最近样本: %+v", s)
	}
}
