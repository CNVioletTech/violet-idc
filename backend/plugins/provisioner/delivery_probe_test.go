package provisioner

// 交付模块：接入点探测、镜像目录（PVE / PVE Cloud / HTTP 驱动）用模拟服务端测成功与失败两种情况。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

// fakePVE 模拟 PVE API：令牌对才回 version，cluster/resources 回两个模板一台普通机。
func fakePVE(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("探测 / 列镜像只允许 GET，收到 %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!smart=sec-123" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"data":null,"message":"authentication failure"}`))
			return
		}
		switch r.URL.Path {
		case "/api2/json/version":
			_, _ = w.Write([]byte(`{"data":{"version":"8.2.4","release":"8.2"}}`))
		case "/api2/json/cluster/resources":
			_, _ = w.Write([]byte(`{"data":[
				{"vmid":9000,"name":"debian-12-tpl","template":1,"node":"pve1"},
				{"vmid":9001,"name":"win2022-tpl","template":1,"node":"pve2"},
				{"vmid":105,"name":"SI-1","template":0,"node":"pve1"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestProxmoxProbe(t *testing.T) {
	srv := fakePVE(t)
	defer srv.Close()

	// 成功：令牌对
	if err := newTestProxmox(srv.URL).ProbeEndpoint(context.Background()); err != nil {
		t.Fatalf("令牌正确时探测应成功: %v", err)
	}
	// 失败：令牌错 → 401
	bad := &proxmoxPlugin{cfgOverride: map[string]string{"api_url": srv.URL, "token_id": "root@pam!smart", "token_secret": "wrong"}}
	err := bad.ProbeEndpoint(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("令牌错误时应报 401，得到 %v", err)
	}
	// 失败：地址连不上
	srv2 := httptest.NewServer(http.NotFoundHandler())
	addr := srv2.URL
	srv2.Close()
	if err := newTestProxmox(addr).ProbeEndpoint(context.Background()); err == nil {
		t.Fatal("地址连不上时应失败")
	}
}

func TestProxmoxListImages(t *testing.T) {
	srv := fakePVE(t)
	defer srv.Close()
	imgs, err := newTestProxmox(srv.URL).ListImages(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(imgs) != 2 || imgs[0].ID != "9000" || imgs[1].ID != "9001" {
		t.Fatalf("只应列出两个模板（按名称排序），得到 %+v", imgs)
	}
}

// fakePVECloud 模拟 PVE Cloud：X-API-Key 对才回数据。
func fakePVECloud(t *testing.T, delay time.Duration) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("只允许 GET，收到 %s %s", r.Method, r.URL.Path)
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		if r.Header.Get("X-API-Key") != "pvk_ok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"invalid api key, secret=leak"}`))
			return
		}
		switch r.URL.Path {
		case "/api/v1/regions":
			_, _ = w.Write([]byte(`{"code":0,"data":[{"id":1,"name":"香港"}]}`))
		case "/api/v1/images":
			if r.URL.Query().Get("type") != "template" {
				t.Errorf("镜像目录应只取 template，得到 %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":[
				{"id":"img-deb12","name":"Debian 12","type":"template","osType":"l26","osFamily":"Debian"},
				{"id":"img-w22","name":"Windows Server 2022","type":"template","osType":"win11","osFamily":"Windows"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestPVECloudProbeAndImages(t *testing.T) {
	srv := fakePVECloud(t, 0)
	defer srv.Close()
	ok := &pvecloudPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "api_key": "pvk_ok"}}
	if err := ok.ProbeEndpoint(context.Background()); err != nil {
		t.Fatalf("密钥正确时探测应成功: %v", err)
	}
	bad := &pvecloudPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "api_key": "pvk_bad"}}
	err := bad.ProbeEndpoint(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("密钥错误时应报 401，得到 %v", err)
	}
	if strings.Contains(err.Error(), "leak") {
		t.Fatalf("错误信息不应带上游响应体: %v", err)
	}
	imgs, err := ok.ListImages(context.Background(), map[string]string{"region": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(imgs) != 2 || imgs[1].OSType != "windows" || imgs[0].OSType != "linux" {
		t.Fatalf("镜像目录不对: %+v", imgs)
	}
}

func TestPVECloudProbeTimeout(t *testing.T) {
	srv := fakePVECloud(t, 500*time.Millisecond)
	defer srv.Close()
	p := &pvecloudPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "api_key": "pvk_ok"}}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := p.ProbeEndpoint(ctx); err == nil {
		t.Fatal("超过 ctx 期限应失败")
	}
}

func TestHTTPDriverProbe(t *testing.T) {
	var gotSig string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("探测只允许 GET，收到 %s", r.Method)
		}
		gotSig = r.Header.Get("X-Smart-Signature")
		if r.URL.Path == "/hooks/health" {
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	ok := &httpDriverPlugin{cfgOverride: map[string]string{"base_url": srv.URL + "/hooks", "secret": "s"}}
	if err := ok.ProbeEndpoint(context.Background()); err != nil {
		t.Fatalf("实现了 /health 的驱动应探测成功: %v", err)
	}
	if gotSig == "" {
		t.Fatal("探测请求也应带签名头")
	}
	old := &httpDriverPlugin{cfgOverride: map[string]string{"base_url": srv.URL + "/legacy", "secret": "s"}}
	err := old.ProbeEndpoint(context.Background())
	if err == nil || !strings.Contains(err.Error(), "GET /health") {
		t.Fatalf("没实现 /health 的驱动应失败并说明原因，得到 %v", err)
	}
}

// 位置标记：可用区的上游位置候选只认这些键（第三步按键合并进开通参数）。
func TestPlacementMarkers(t *testing.T) {
	cases := []struct {
		p           plugin.Plugin
		zone, route []string
	}{
		{&proxmoxPlugin{}, []string{"node", "storage"}, []string{"bridge"}},
		{&pvecloudPlugin{}, []string{"region", "node"}, []string{"ip_pool"}},
	}
	for _, c := range cases {
		name := c.p.Manifest().Name
		if got := keysOf(plugin.PlacementFields(c.p.Manifest(), plugin.PlacementZone)); strings.Join(got, ",") != strings.Join(c.zone, ",") {
			t.Errorf("%s 可用区级位置 = %v，想要 %v", name, got, c.zone)
		}
		if got := keysOf(plugin.PlacementFields(c.p.Manifest(), plugin.PlacementRoute)); strings.Join(got, ",") != strings.Join(c.route, ",") {
			t.Errorf("%s 线路级位置 = %v，想要 %v", name, got, c.route)
		}
	}
}

func keysOf(fs []plugin.ConfigField) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Key)
	}
	return out
}
