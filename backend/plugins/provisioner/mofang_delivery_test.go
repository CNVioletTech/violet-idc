package provisioner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// fakeMofang 模拟魔方云：账号密码对才发令牌；区域、节点镜像只读。
func fakeMofangDelivery(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/login":
			var b map[string]string
			_ = sonic.ConfigDefault.NewDecoder(r.Body).Decode(&b)
			if b["username"] != "admin" || b["password"] != "right" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"用户名或密码错误"}`))
				return
			}
			_, _ = w.Write([]byte(`"tok-123"`))
			return
		case r.Method != http.MethodGet:
			t.Errorf("除登录外只允许 GET，收到 %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("access-token") != "tok-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/areas":
			_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"香港"}]}`))
		case "/v1/nodes":
			_, _ = w.Write([]byte(`{"data":[{"id":10,"name":"HK-01"},{"id":11,"name":"HK-02"}]}`))
		case "/v1/node_images":
			if r.URL.Query().Get("id") == "10" {
				_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"Debian","image":[{"id":101,"name":"Debian 12 x64"}]},
					{"id":2,"name":"Windows","image":[{"id":201,"name":"Windows Server 2022"}]}]}`))
			} else {
				_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"Debian","image":[{"id":101,"name":"Debian 12 x64"},{"id":102,"name":"Debian 11 x64"}]}]}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	return srv, &calls
}

func TestMofangProbe(t *testing.T) {
	srv, calls := fakeMofangDelivery(t)
	defer srv.Close()

	ok := &mofangPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "username": "admin", "password": "right"}}
	if err := ok.ProbeEndpoint(context.Background()); err != nil {
		t.Fatalf("账号密码正确时探测应成功: %v", err)
	}
	if strings.Join(*calls, ",") != "POST /v1/login,GET /v1/areas" {
		t.Fatalf("探测只应登录 + 读区域列表，实际调用 %v", *calls)
	}

	bad := &mofangPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "username": "admin", "password": "wrong"}}
	err := bad.ProbeEndpoint(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("密码错误时应失败（401），得到 %v", err)
	}

	tokOnly := &mofangPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "access_token": "expired"}}
	if err := tokOnly.ProbeEndpoint(context.Background()); err == nil || !strings.Contains(err.Error(), "http 401") {
		t.Fatalf("固定 token 失效时应失败，得到 %v", err)
	}
}

func TestMofangListImages(t *testing.T) {
	srv, _ := fakeMofangDelivery(t)
	defer srv.Close()
	p := &mofangPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "username": "admin", "password": "right"}}

	byNode, err := p.ListImages(context.Background(), map[string]string{"region": "1", "node": "10"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byNode) != 2 || byNode[0].Group != "Debian" || byNode[1].Name != "Windows Server 2022" {
		t.Fatalf("按节点列镜像不对: %+v", byNode)
	}
	// 只有区域：列区域下全部节点再按 ID 去重（101 两个节点都有）
	byRegion, err := p.ListImages(context.Background(), map[string]string{"region": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byRegion) != 3 {
		t.Fatalf("按区域列镜像应去重成 3 个，得到 %+v", byRegion)
	}
	if _, err := p.ListImages(context.Background(), nil); err == nil {
		t.Fatal("没有位置时应提示先绑定区域或节点")
	}
}

func TestMofangPlacementMarkers(t *testing.T) {
	got := keysOf(plugin.PlacementFields((&mofangPlugin{}).Manifest(), plugin.PlacementZone))
	if strings.Join(got, ",") != "region,node" {
		t.Fatalf("魔方云可用区级位置 = %v", got)
	}
}
