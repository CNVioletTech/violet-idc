package provisioner

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// newDriverServer 起一个按契约校验签名的假第三方开通服务。
func newDriverServer(t *testing.T, secret string, handler func(path string, body map[string]any) (int, any)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Smart-Timestamp")
		nonce := r.Header.Get("X-Smart-Nonce")
		if len(nonce) != 32 {
			t.Errorf("X-Smart-Nonce = %q, 期望 32 位十六进制", nonce)
		}
		// v2 签名域：ts.method.path.nonce.body
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + "." + r.Method + "." + r.URL.EscapedPath() + "." + nonce + "."))
		mac.Write(raw)
		want := hex.EncodeToString(mac.Sum(nil))
		if r.Header.Get("X-Smart-Signature") != want {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"bad signature"}`))
			return
		}
		var body map[string]any
		_ = sonic.Unmarshal(raw, &body)
		code, data := handler(r.URL.Path, body)
		resp, _ := sonic.Marshal(map[string]any{"code": code, "message": "err-msg", "data": data})
		_, _ = w.Write(resp)
	}))
}

func newTestDriver(baseURL string) *httpDriverPlugin {
	return &httpDriverPlugin{cfgOverride: map[string]string{
		"base_url": baseURL,
		"secret":   "shhh",
	}}
}

func TestHTTPDriverProvision(t *testing.T) {
	var got map[string]any
	srv := newDriverServer(t, "shhh", func(path string, body map[string]any) (int, any) {
		if path != "/provision" {
			t.Errorf("path = %s", path)
		}
		got = body
		return 0, map[string]any{
			"external_id": "ext-9",
			"status":      "running",
			"access_info": map[string]any{"ip": "10.0.0.9"},
		}
	})
	defer srv.Close()
	p := newTestDriver(srv.URL)

	res, err := p.Provision(context.Background(), plugin.ProvisionRequest{
		OrderID: 7, TenantID: 3, ProductID: 5, InstanceNo: "SI-HD-1",
		Specs: map[string]any{"cpu": 2},
		Extra: map[string]any{"params": `{"plan":"c2m4"}`},
	})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if res.ExternalID != "ext-9" || res.Status != "running" || res.AccessInfo["ip"] != "10.0.0.9" {
		t.Fatalf("结果错误: %+v", res)
	}
	// 商品参数 JSON 应被解开透传，而不是字符串
	if pm, ok := got["params"].(map[string]any); !ok || pm["plan"] != "c2m4" {
		t.Fatalf("params 未按 JSON 透传: %+v", got["params"])
	}
	if got["instance_no"] != "SI-HD-1" {
		t.Fatalf("instance_no 缺失: %+v", got)
	}
}

func TestHTTPDriverErrors(t *testing.T) {
	// code != 0 → 失败并透传 message
	srv := newDriverServer(t, "shhh", func(string, map[string]any) (int, any) { return 1001, nil })
	defer srv.Close()
	p := newTestDriver(srv.URL)
	if _, err := p.Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: "x"}); err == nil {
		t.Fatalf("code!=0 应报错")
	}

	// 缺 external_id → 失败
	srv2 := newDriverServer(t, "shhh", func(string, map[string]any) (int, any) {
		return 0, map[string]any{"status": "running"}
	})
	defer srv2.Close()
	if _, err := newTestDriver(srv2.URL).Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: "x"}); err == nil {
		t.Fatalf("缺 external_id 应报错")
	}

	// 签名密钥不一致 → 401 失败
	srv3 := newDriverServer(t, "other-secret", func(string, map[string]any) (int, any) { return 0, nil })
	defer srv3.Close()
	if err := newTestDriver(srv3.URL).Suspend(context.Background(), plugin.ResourceRef{ExternalID: "e"}, "due"); err == nil {
		t.Fatalf("签名不一致应报错")
	}
}

func TestHTTPDriverVerbsAndStatus(t *testing.T) {
	paths := []string{}
	srv := newDriverServer(t, "shhh", func(path string, body map[string]any) (int, any) {
		paths = append(paths, path)
		if path == "/status" {
			return 0, map[string]any{"status": "stopped", "metrics": map[string]any{"cpu_usage": 12.5}}
		}
		if body["external_id"] != "ext-9" {
			t.Errorf("%s 缺 external_id: %+v", path, body)
		}
		return 0, nil
	})
	defer srv.Close()
	p := newTestDriver(srv.URL)
	ref := plugin.ResourceRef{InstanceNo: "SI-HD-1", ExternalID: "ext-9"}

	if err := p.Suspend(context.Background(), ref, "due"); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if err := p.Unsuspend(context.Background(), ref); err != nil {
		t.Fatalf("Unsuspend: %v", err)
	}
	if err := p.ChangePlan(context.Background(), ref, map[string]any{"cpu": 4}); err != nil {
		t.Fatalf("ChangePlan: %v", err)
	}
	if err := p.Terminate(context.Background(), ref, "expired"); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	st, err := p.QueryStatus(context.Background(), ref)
	if err != nil || st.Status != "stopped" || st.Metrics["cpu_usage"] != 12.5 {
		t.Fatalf("QueryStatus: %v %+v", err, st)
	}
	want := []string{"/suspend", "/unsuspend", "/change-plan", "/terminate", "/status"}
	for i, w := range want {
		if paths[i] != w {
			t.Fatalf("动词路径错误: %v", paths)
		}
	}
}
