package ws

import (
	"testing"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
)

// 冒烟 B-04：配了跨域名单、名单里没写本站地址时，控制台自己的 WebSocket（同源）被拒。
// 同源一律放行；跨源仍按名单。
func TestCheckOrigin(t *testing.T) {
	prev := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prev })

	type hdr = map[string]string
	cases := []struct {
		name    string
		allow   []string
		host    string
		headers hdr
		want    bool
	}{
		{"无 Origin（非浏览器客户端）", []string{"https://admin.example.com"}, "localhost:3250", hdr{}, true},
		{"同源且配了名单", []string{"https://admin.example.com"}, "localhost:3250", hdr{"Origin": "http://localhost:3250"}, true},
		{"同源且没配名单", nil, "localhost:3250", hdr{"Origin": "http://localhost:3250"}, true},
		{"跨源不在名单", []string{"https://admin.example.com"}, "localhost:3250", hdr{"Origin": "https://evil.example.net"}, false},
		{"跨源在名单", []string{"https://admin.example.com"}, "api.example.com", hdr{"Origin": "https://admin.example.com"}, true},
		{"跨源、名单是 *", []string{"*"}, "api.example.com", hdr{"Origin": "https://any.example.net"}, true},
		{"跨源、没配名单", nil, "api.example.com", hdr{"Origin": "https://evil.example.net"}, false},
		{"端口不同不算同源", []string{"https://admin.example.com"}, "localhost:3250", hdr{"Origin": "http://localhost:5173"}, false},
		{"反代：X-Forwarded-Host + Proto", []string{"https://admin.example.com"}, "127.0.0.1:3002",
			hdr{"Origin": "https://www.example.com", "X-Forwarded-Host": "www.example.com", "X-Forwarded-Proto": "https"}, true},
		{"反代：声明了 https，http 页面不算同源", []string{"https://admin.example.com"}, "www.example.com",
			hdr{"Origin": "http://www.example.com", "X-Forwarded-Proto": "https"}, false},
		{"反代：默认端口写不写都一样", []string{"https://admin.example.com"}, "www.example.com",
			hdr{"Origin": "https://www.example.com:443", "X-Forwarded-Proto": "https"}, true},
		{"反代：没传协议头，只比 host", []string{"https://admin.example.com"}, "www.example.com",
			hdr{"Origin": "https://www.example.com"}, true},
		{"多级反代取第一个", []string{"https://admin.example.com"}, "127.0.0.1:3002",
			hdr{"Origin": "https://www.example.com", "X-Forwarded-Host": "www.example.com, edge.example.com", "X-Forwarded-Proto": "https, http"}, true},
		{"大小写不敏感", nil, "WWW.Example.com", hdr{"Origin": "http://www.example.COM"}, true},
		{"非 http(s) 的 Origin", nil, "www.example.com", hdr{"Origin": "file://www.example.com"}, false},
		{"Origin 是 null", []string{"https://admin.example.com"}, "www.example.com", hdr{"Origin": "null"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Security.CORS.AllowOrigins = tc.allow
			globals.Cfg = cfg
			c := app.NewContext(0)
			c.Request.SetRequestURI("/api/v1/admin/ws")
			c.Request.Header.SetHost(tc.host)
			for k, v := range tc.headers {
				c.Request.Header.Set(k, v)
			}
			if got := checkOrigin(c); got != tc.want {
				t.Fatalf("checkOrigin = %v, want %v", got, tc.want)
			}
		})
	}
}
