package provisioner

// 开通插件在拨号阶段拦内网地址（安全检查第 3 条的另一半，v26-polish A1）。
//
// 写入侧（保存配置、测试未保存的配置）只解析一次地址；插件发请求时 Transport 自己再解析，
// 域名在两次之间换成内网地址（DNS rebinding）就绕过去了。现在插件的传输层在 connect 那一刻检查目标 IP。
// 这里用 httptest 的 127.0.0.1 当「内网目标」：关掉放行开关时，各插件的「测试连接」一个字节都发不到它，
// 报错写明是内网地址；打开开关（自建内网、测试环境）照常连得上。用 localhost 这个主机名模拟
// 「保存时解析到公网、发请求时解析到内网」——检查发生在解析之后，主机名骗不过去。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"
)

// dialGuardPlugins 本构建里有的、带「测试连接」的开通插件（商业版另见 dialguard_pro_test.go）。
var dialGuardPlugins = []string{"proxmox", pvecloudName, "httpdriver"}

func dialGuardCfg(base string) map[string]string {
	return map[string]string{
		"base_url": base, "api_url": base,
		"username": "admin", "password": "pw", "api_key": "pvk_test", "secret": "s3cret",
		"api_token": "tok", "api_password": "pw", "api_secret": "s3cret",
		"token_id": "root@pam!smart", "token_secret": "sec",
	}
}

// setAllowPrivate 切放行开关，并清掉共享传输层里的空闲连接：开关在真实部署里启动后就不变，
// 测试里来回切时，上一轮放行时建好的连接留在连接池里会被下一个插件直接复用、不再拨号。
func setAllowPrivate(t *testing.T, v string) {
	t.Helper()
	t.Setenv(netguard.AllowPrivatePluginURLEnv, v)
	for _, rt := range []http.RoundTripper{netguard.PluginTransport(), netguard.PluginTransportInsecure()} {
		if tr, ok := rt.(*http.Transport); ok {
			tr.CloseIdleConnections()
		}
	}
}

func probeVia(t *testing.T, name, base string) error {
	t.Helper()
	base0, ok := plugin.Get(name)
	if !ok {
		t.Fatalf("插件 %s 没注册", name)
	}
	conf, ok := base0.(plugin.Configurable)
	if !ok {
		t.Fatalf("插件 %s 不支持配置", name)
	}
	pr, ok := conf.WithConfig(dialGuardCfg(base)).(plugin.EndpointProber)
	if !ok {
		t.Fatalf("插件 %s 没有测试连接", name)
	}
	return pr.ProbeEndpoint(context.Background())
}

func runDialGuard(t *testing.T, names []string) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"msg":"内网服务的响应内容"}`))
	}))
	defer srv.Close()
	// 同一个端口的主机名写法：localhost 在发请求时才解析成 127.0.0.1
	byName := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			setAllowPrivate(t, "false")
			for _, base := range []string{srv.URL, byName} {
				before := hits.Load()
				err := probeVia(t, name, base)
				if err == nil || !strings.Contains(err.Error(), "不允许连接内网") {
					t.Fatalf("%s 连 %s：应在拨号阶段被拦下，得到 %v", name, base, err)
				}
				if strings.Contains(err.Error(), "内网服务的响应内容") {
					t.Fatalf("%s：被拦下了却带回了内网的响应: %v", name, err)
				}
				if hits.Load() != before {
					t.Fatalf("%s 连 %s：请求不该到达内网服务", name, base)
				}
			}

			setAllowPrivate(t, "true")
			before := hits.Load()
			err := probeVia(t, name, srv.URL)
			if err != nil && strings.Contains(err.Error(), "不允许连接内网") {
				t.Fatalf("%s：打开 %s 后不该再拦: %v", name, netguard.AllowPrivatePluginURLEnv, err)
			}
			if hits.Load() == before {
				t.Fatalf("%s：打开放行开关后请求应能到达服务（err=%v）", name, err)
			}
		})
	}
}

func TestDialGuard_PluginsBlockPrivateAtDial(t *testing.T) {
	runDialGuard(t, dialGuardPlugins)
}

// PVE 开了「跳过证书校验」走另一个传输层实例，同样要拦。
func TestDialGuard_ProxmoxInsecureTLS(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	p := &proxmoxPlugin{cfgOverride: map[string]string{"api_url": srv.URL, "token_id": "root@pam!smart",
		"token_secret": "sec", "insecure_tls": "yes"}}

	setAllowPrivate(t, "false")
	if err := p.ProbeEndpoint(context.Background()); err == nil || !strings.Contains(err.Error(), "不允许连接内网") {
		t.Fatalf("跳过证书校验的 PVE 也应在拨号阶段被拦: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("请求不该到达内网服务")
	}
	setAllowPrivate(t, "true")
	_ = p.ProbeEndpoint(context.Background())
	if hits.Load() == 0 {
		t.Fatal("打开放行开关后（自签证书、跳过校验）应能连上")
	}
}
