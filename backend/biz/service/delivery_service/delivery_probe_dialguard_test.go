package delivery_service

// 「测试连接」不能拿来探内网（安全检查第 3 条的另一半，v26-polish A1）。
//
// 已保存的接入点地址是保存那一刻校验过的；之后域名换成内网地址（DNS rebinding），以前插件照样连过去，
// 还把内网服务的响应带回界面。现在插件的传输层在拨号那一刻检查目标 IP：这里把接入点直接写进库（模拟
// 「保存时是公网、现在解析到内网」），地址用 127.0.0.1 的假 PVE。放行开关关着时，测试连接失败、写明是内网地址、
// 一个请求都没到假 PVE；打开开关（测试环境、自建内网）照常通过。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"Printf/backend_template/pkg/netguard"
)

func TestTestEndpoint_BlocksPrivateAtDial(t *testing.T) {
	f := setup(t)
	var hits atomic.Int64
	inner := fakePVESrv(t)
	defer inner.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	byName := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)

	resetConns := func(v string) {
		t.Setenv(netguard.AllowPrivatePluginURLEnv, v)
		for _, rt := range []http.RoundTripper{netguard.PluginTransport(), netguard.PluginTransportInsecure()} {
			if tr, ok := rt.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
		}
	}

	for _, base := range []string{srv.URL, byName} {
		ep := f.endpoint("proxmox", "PVE-内网", map[string]string{"api_url": base, "token_id": "root@pam!smart", "token_secret": "sec"})
		resetConns("false")
		r, fl := TestEndpoint(f.ctx, ep)
		if fl != nil {
			t.Fatalf("测试连接返回错误码 %d", fl.Code)
		}
		if r.OK || r.Status != "error" || !strings.Contains(r.Error, "不允许连接内网") || strings.Contains(r.Error, "连接超时") {
			t.Fatalf("%s：测试连接应在拨号阶段被拦下，得到 %+v", base, r)
		}
		if hits.Load() != 0 {
			t.Fatalf("%s：被拦的探测不该到达内网服务", base)
		}

		resetConns("true")
		r, fl = TestEndpoint(f.ctx, ep)
		if fl != nil || !r.OK {
			t.Fatalf("%s：打开 %s 后测试连接应通过: %+v %+v", base, netguard.AllowPrivatePluginURLEnv, r, fl)
		}
		hits.Store(0)
	}
}
