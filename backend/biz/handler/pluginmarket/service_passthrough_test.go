package pluginmarket

// 接口约定 7.2：插件市场带上本站授权码拉目录，把 service（我的档位）、每个插件的月价、三档折扣、
// my_*（我的折扣 / 折后价）透传给前端（字段名就是前端 7055140 在读的）；授权不可用时照旧原价目录。

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/licensecore"
	"Printf/backend_template/pkg/market"

	"github.com/bytedance/sonic"
	hconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

// pipeListener 进程内的「网络」：市场客户端拨号拿到的是 net.Pipe 的一端（本机回环端口在这里连不上）。
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { close(l.done); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.UnixAddr{Name: "pipe", Net: "pipe"} }
func (l *pipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.conns <- c2:
		return c1, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fakeAuth 照授权服务 /v1/market/plugins 的形状回：带了授权码（且域名对）才给 service 和 my_*。
type fakeAuth struct {
	mu      sync.Mutex
	headers []string
	domains []string
}

func (f *fakeAuth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.headers = append(f.headers, r.Header.Get(market.LicenseHeader))
	f.domains = append(f.domains, r.URL.Query().Get("domain"))
	f.mu.Unlock()
	item := map[string]any{"slug": "zz_paid_demo", "title": "收费演示", "price_cents": 19900, "monthly_cents": 1990,
		"discount_standard_bp": 8000, "discount_enterprise_bp": 7000, "discount_custom_bp": 6000, "paid": true}
	body := map[string]any{"ok": true}
	if r.Header.Get(market.LicenseHeader) == "lic-1" && r.URL.Query().Get("domain") == "idc.example.com" {
		item["my_discount_bp"], item["my_price_cents"], item["my_monthly_cents"] = 7000, 13930, 1393
		body["service"] = map[string]any{"tier": "enterprise", "tier_name": "企业版",
			"tier_names":      map[string]any{"zh-CN": "企业版", "en-US": "Enterprise"},
			"license_service": "active", "can_buy_plugin": true, "can_update": true, "official_discount_bp": 7000,
			"renew_url": "javascript:alert(1)"}
	}
	body["list"] = []any{item}
	if r.URL.Path == "/v1/market/plugins/smart/zz_paid_demo" {
		delete(body, "list")
		body["data"], body["docs"] = item, []any{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func useMarket(t *testing.T) *fakeAuth {
	t.Helper()
	f := &fakeAuth{}
	l := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	oldTr := http.DefaultTransport
	tr := oldTr.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext, tr.DialTLSContext = l.dial, l.dial
	http.DefaultTransport = tr
	Init(market.New("https://auth.test", "smart")) // 客户端建的时候克隆上面这个 Transport
	http.DefaultTransport = oldTr
	t.Cleanup(func() {
		_ = srv.Close()
		client = nil
	})
	return f
}

// useLicense 装一份授权：证书绑 idc.example.com，本站域名 domain（对不上 = 授权不可用）。
func useLicense(t *testing.T, domain string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := licensecore.Sign(licensecore.Payload{Jti: "lic-1", Product: "smart", Edition: "community",
		Domain: "idc.example.com", Iat: time.Now().Add(-time.Hour).Unix(),
		Exp: time.Now().Add(14 * 24 * time.Hour).Unix()}, priv)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := json.Marshal(map[string]any{"token": tok, "last_checkin": time.Now().Unix()})
	path := filepath.Join(t.TempDir(), "license.json")
	if err := os.WriteFile(path, state, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := license.New(license.Options{Product: "smart", PublicKey: base64.StdEncoding.EncodeToString(pub),
		ServerURL: "https://auth.test", Domain: domain, Version: "2.6.3.0", StatePath: path})
	if err != nil {
		t.Fatal(err)
	}
	license.SetGlobal(m)
	t.Cleanup(func() { license.SetGlobal(nil) })
}

func getMarket(t *testing.T, path, lang string) map[string]any {
	t.Helper()
	r := route.NewEngine(hconfig.NewOptions(nil))
	r.GET("/api/v1/admin/plugin-market", List)
	r.GET("/api/v1/admin/plugin-market/:slug", Detail)
	var hdr []ut.Header
	if lang != "" {
		hdr = append(hdr, ut.Header{Key: "Accept-Language", Value: lang})
	}
	resp := ut.PerformRequest(r, http.MethodGet, path, nil, hdr...).Result()
	var out struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	if err := sonic.Unmarshal(resp.Body(), &out); err != nil || !out.Success {
		t.Fatalf("返回不对 %v %s", err, resp.Body())
	}
	return out.Data
}

func TestMarketPassesServiceAndMyPrice(t *testing.T) {
	f := useMarket(t)
	useLicense(t, "idc.example.com")

	data := getMarket(t, "/api/v1/admin/plugin-market?refresh=0", "en")
	if f.headers[len(f.headers)-1] != "lic-1" || f.domains[len(f.domains)-1] != "idc.example.com" {
		t.Fatalf("授权有效时应带授权码和本站域名: %v %v", f.headers, f.domains)
	}
	svc, _ := data["service"].(map[string]any)
	if svc == nil || svc["tier"] != "enterprise" || svc["tier_name"] != "Enterprise" || svc["official_discount_bp"] != float64(7000) {
		t.Fatalf("顶层 service 透传、档位名按界面语言: %v", data["service"])
	}
	if svc["renew_url"] != "" {
		t.Fatalf("非 http(s) 链接要丢掉: %v", svc["renew_url"])
	}
	list, _ := data["list"].([]any)
	it, _ := list[0].(map[string]any)
	for k, want := range map[string]float64{"price_cents": 19900, "monthly_cents": 1990, "discount_standard_bp": 8000,
		"discount_enterprise_bp": 7000, "discount_custom_bp": 6000, "my_discount_bp": 7000, "my_price_cents": 13930, "my_monthly_cents": 1393} {
		if it[k] != want {
			t.Errorf("插件的 %s 应为 %v，得到 %v", k, want, it[k])
		}
	}

	// 详情也带
	d := getMarket(t, "/api/v1/admin/plugin-market/zz_paid_demo", "zh")
	if svc, _ := d["service"].(map[string]any); svc == nil || svc["tier_name"] != "企业版" {
		t.Fatalf("详情也有 service（中文界面中文档位名）: %v", d["service"])
	}
	if it, _ := d["data"].(map[string]any); it["my_price_cents"] != float64(13930) || it["monthly_cents"] != float64(1990) {
		t.Fatalf("详情的 my_* 和月价: %v", d["data"])
	}
}

// 授权不可用（这里是本站域名和证书对不上）：不带授权码，照旧原价目录；service 为 null、没有 my_*。
func TestMarketWithoutUsableLicenseIsPublicCatalog(t *testing.T) {
	f := useMarket(t)
	useLicense(t, "other.example.com")
	if st := license.Global().Status(); st.State != license.StateUnavailable {
		t.Fatalf("前提：授权应不可用，得到 %s", st.State)
	}
	data := getMarket(t, "/api/v1/admin/plugin-market?refresh=0", "")
	if f.headers[len(f.headers)-1] != "" || f.domains[len(f.domains)-1] != "" {
		t.Fatalf("授权不可用时不该带授权码: %v %v", f.headers, f.domains)
	}
	if v, ok := data["service"]; !ok || v != nil {
		t.Fatalf("service 键要在、值为 null: %v", data)
	}
	it := data["list"].([]any)[0].(map[string]any)
	if _, has := it["my_price_cents"]; has || it["price_cents"] != float64(19900) || it["discount_standard_bp"] != float64(8000) {
		t.Fatalf("原价目录：没有 my_*，原价和三档公开折扣照常: %v", it)
	}

	// 没启用授权（从源码自己编、没配公钥）同样是原价目录
	license.SetGlobal(nil)
	data = getMarket(t, "/api/v1/admin/plugin-market?refresh=1", "")
	if f.headers[len(f.headers)-1] != "" || data["service"] != nil {
		t.Fatalf("没启用授权时按公开目录: %v", data)
	}
}
