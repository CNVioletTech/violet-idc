package middleware

import (
	"context"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

// probe 造一个请求跑一遍中间件，返回本次命中的问题集合。
func probe(t *testing.T, method, uri string, headers map[string]string) map[string]int64 {
	t.Helper()
	DeployProbeReset()
	c := app.NewContext(0)
	c.Request.SetMethod(method)
	c.Request.SetRequestURI(uri)
	c.Request.URI().SetScheme("http")
	for k, v := range headers {
		c.Request.Header.Set(k, v)
	}
	DeployProbe()(context.Background(), c)
	got := map[string]int64{}
	for _, s := range DeployProbeRead() {
		got[s.Key] = s.Count
	}
	return got
}

func TestDeployProbe_ForwardedProto(t *testing.T) {
	host := map[string]string{"Host": "cloud.example.com"}
	h := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range host {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// https 页面发来的请求 + 没有协议头 → 命中
	got := probe(t, "GET", "http://cloud.example.com/api/v1/admin/info",
		h(map[string]string{"Referer": "https://cloud.example.com/console/"}))
	if got[DeployIssueForwardedProto] != 1 {
		t.Errorf("应命中协议头缺失, got %v", got)
	}

	// 反代传了协议头 → 不该命中
	got = probe(t, "GET", "http://cloud.example.com/api/v1/admin/info",
		h(map[string]string{"Referer": "https://cloud.example.com/console/", "X-Forwarded-Proto": "https"}))
	if got[DeployIssueForwardedProto] != 0 {
		t.Errorf("配好了不该报, got %v", got)
	}

	// 别的站点跳过来的：说明不了本站的部署形态
	got = probe(t, "GET", "http://cloud.example.com/api/v1/admin/info",
		h(map[string]string{"Referer": "https://other.example.org/x"}))
	if got[DeployIssueForwardedProto] != 0 {
		t.Errorf("外站来源不该报, got %v", got)
	}

	// 明文访问（本来就没有 https）不该报
	got = probe(t, "GET", "http://cloud.example.com/api/v1/admin/info",
		h(map[string]string{"Referer": "http://cloud.example.com/console/"}))
	if got[DeployIssueForwardedProto] != 0 {
		t.Errorf("http 来源不该报, got %v", got)
	}

	// 没有 Referer/Origin 的请求（API 直调、健康检查）不该报
	if got = probe(t, "GET", "http://cloud.example.com/health", h(nil)); len(got) != 0 {
		t.Errorf("无来源头不该报, got %v", got)
	}
}

func TestDeployProbe_WebSocket(t *testing.T) {
	for _, p := range []string{"/api/v1/ws", "/api/v1/admin/ws", "/api/v1/console/ws/abc"} {
		got := probe(t, "GET", "http://cloud.example.com"+p, map[string]string{"Host": "cloud.example.com"})
		if got[DeployIssueWebSocket] != 1 {
			t.Errorf("%s 应命中升级头缺失, got %v", p, got)
		}
	}
	// 升级头带上了 → 不报
	got := probe(t, "GET", "http://cloud.example.com/api/v1/ws",
		map[string]string{"Host": "cloud.example.com", "Upgrade": "websocket"})
	if got[DeployIssueWebSocket] != 0 {
		t.Errorf("带升级头不该报, got %v", got)
	}
	// 普通接口不该被当成 ws
	got = probe(t, "GET", "http://cloud.example.com/api/v1/admin/wsx",
		map[string]string{"Host": "cloud.example.com"})
	if got[DeployIssueWebSocket] != 0 {
		t.Errorf("非 ws 路径不该报, got %v", got)
	}
}

func TestHttpsOrigin(t *testing.T) {
	mk := func(host string, hdr map[string]string) *app.RequestContext {
		c := app.NewContext(0)
		c.Request.SetRequestURI("http://" + host + "/x")
		c.Request.SetHost(host)
		for k, v := range hdr {
			c.Request.Header.Set(k, v)
		}
		return c
	}
	if got := httpsOrigin(mk("a.com", map[string]string{"Origin": "https://a.com"})); got == "" {
		t.Error("同主机 Origin 应命中")
	}
	if got := httpsOrigin(mk("a.com", map[string]string{"Origin": "https://a.com.evil.net"})); got != "" {
		t.Errorf("前缀相同但不同主机不该命中: %q", got)
	}
	if got := httpsOrigin(mk("a.com", map[string]string{"Referer": "https://A.COM/console/"})); got == "" {
		t.Error("主机名比对应大小写不敏感")
	}
}
