package httpx

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func guardClient(g DialGuard) *http.Client {
	return &http.Client{Timeout: 5 * time.Second, Transport: g.Transport(nil), CheckRedirect: NoRedirect}
}

// 拨号阶段拦内网：字面 IP、在发请求时才解析成内网的主机名都拦；放行开关打开后照常连。
func TestDialGuard_BlocksPrivateAtConnect(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "secret")
	}))
	defer srv.Close()
	byName := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)

	allow := false
	g := DialGuard{Allow: func() bool { return allow }, Subject: "开通插件", Hint: "设 X=true 放行"}
	c := guardClient(g)
	for _, u := range []string{srv.URL, byName} {
		_, err := c.Get(u)
		var be *BlockedDialError
		if err == nil || !errors.As(err, &be) {
			t.Fatalf("%s 应被拦下（BlockedDialError），得到 %v", u, err)
		}
		if !strings.Contains(err.Error(), "开通插件不允许连接内网") || !strings.Contains(err.Error(), "设 X=true 放行") {
			t.Fatalf("文案不对: %v", err)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("被拦的请求不该到达服务")
	}

	allow = true // 每次拨号都重新看开关
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatalf("放行后应能连上: %v", err)
	}
	_ = resp.Body.Close()
	if hits.Load() != 1 {
		t.Fatalf("放行后应到达服务一次，实际 %d", hits.Load())
	}
}

// 公网地址照常放行（只看 control 的判定，不真的连外网）。
func TestDialGuard_ControlAllowsPublic(t *testing.T) {
	g := DialGuard{}
	for _, a := range []string{"203.0.113.7:443", "[2001:db8::1]:443"} {
		if err := g.control("tcp", a, nil); err != nil {
			t.Fatalf("%s 是公网 / 文档网段，不该拦: %v", a, err)
		}
	}
	for _, a := range []string{"10.1.2.3:80", "100.100.100.200:80", "169.254.169.254:80", "[::1]:80", "[fe80::1%en0]:80", "bad"} {
		if err := g.control("tcp", a, nil); err == nil {
			t.Fatalf("%s 应被拦", a)
		}
	}
}

// 走代理：连代理本身放行（运维配的，代理常在本机），目标是字面内网 IP 的在交给代理前就拦下。
func TestDialGuard_Proxy(t *testing.T) {
	var proxied atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1) // 正向代理收到的是完整 URL；这里直接回 200 当作代理转发成功
		_, _ = io.WriteString(w, "via proxy "+r.URL.Host)
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	g := DialGuard{Proxy: func(*http.Request) (*url.URL, error) { return pu, nil }}
	c := guardClient(g)

	resp, err := c.Get("http://upstream.example.com/api")
	if err != nil {
		t.Fatalf("经代理访问公网主机名应放行（代理地址在本机也一样）: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if proxied.Load() != 1 || !strings.Contains(string(body), "upstream.example.com") {
		t.Fatalf("应经代理转发: hits=%d body=%s", proxied.Load(), body)
	}

	_, err = c.Get("http://10.0.0.8/api")
	var be *BlockedDialError
	if err == nil || !errors.As(err, &be) {
		t.Fatalf("经代理访问字面内网 IP 应在交给代理前拦下: %v", err)
	}
	if proxied.Load() != 1 {
		t.Fatal("被拦的请求不该到达代理")
	}
}
