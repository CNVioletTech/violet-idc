package provisioner

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// newXinsslServer 模拟 XinSSL 开放接口（免费 /api/open/v1 + 付费 /api/open/v1/paid）。
func newXinsslServer(t *testing.T) (*httptest.Server, *[]string, *[]map[string]any) {
	t.Helper()
	calls := []string{}
	bodies := []map[string]any{}
	verified := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "xssl_test" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"detail":"invalid api key"}`))
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if len(raw) > 0 {
			_ = sonic.Unmarshal(raw, &body)
			bodies = append(bodies, body)
		}
		ok := func(data any) {
			resp, _ := sonic.Marshal(map[string]any{"code": 0, "message": "ok", "data": data})
			_, _ = w.Write(resp)
		}
		p := r.URL.Path
		switch {
		case p == "/api/open/v1/meta":
			ok(map[string]any{"brands": []any{map[string]any{"key": "letsencrypt", "name": "Let's Encrypt"}}, "fixed_days": 90})
		case p == "/api/open/v1/paid/products":
			ok(map[string]any{"list": []any{map[string]any{"id": 57, "name": "Certum DV", "price": "99.00"}}, "total": 1})
		case p == "/api/open/v1/ssl/orders" && r.Method == http.MethodPost:
			ok(map[string]any{"order_id": 42, "status": "pending", "challenge": map[string]any{"type": "dns", "host": "_acme-challenge.www.example.com", "value": "abc"}})
		case p == "/api/open/v1/paid/orders" && r.Method == http.MethodPost:
			ok(map[string]any{"order_id": "PC1001", "status": "pending"})
		case p == "/api/open/v1/ssl/orders/42":
			st := "pending"
			if verified["42"] {
				st = "issued"
			}
			ok(map[string]any{"order_id": 42, "status": st, "domain": "www.example.com", "validate": "dns"})
		case p == "/api/open/v1/ssl/orders/42/challenge":
			ok(map[string]any{"type": "dns", "host": "_acme-challenge.www.example.com", "value": "abc"})
		case p == "/api/open/v1/ssl/orders/42/verify":
			verified["42"] = true
			ok(map[string]any{"order_id": 42, "status": "issued"})
		case p == "/api/open/v1/ssl/orders/42/certificate":
			ok(map[string]any{"certificate": "-----BEGIN CERTIFICATE-----", "private_key": "-----BEGIN " + "PRIVATE KEY-----"})
		case p == "/api/open/v1/ssl/orders/42/download":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write([]byte("PK\x03\x04zip"))
		case p == "/api/open/v1/ssl/orders/42/cancel":
			if verified["42"] {
				_, _ = w.Write([]byte(`{"code":400,"message":"已签发不可取消"}`))
				return
			}
			ok(nil)
		case p == "/api/open/v1/paid/orders/PC1001":
			ok(map[string]any{"order_id": "PC1001", "status": "pending", "domains": []any{"*.example.com"}})
		case p == "/api/open/v1/paid/orders/PC1001/cancel":
			ok(map[string]any{"refunded": true})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"detail":"no route"}`))
		}
	}))
	return srv, &calls, &bodies
}

func newTestXinssl(baseURL string) *xinsslPlugin {
	return &xinsslPlugin{cfgOverride: map[string]string{"base_url": baseURL, "api_key": "xssl_test"}}
}

func TestXinsslFreeFlow(t *testing.T) {
	srv, calls, bodies := newXinsslServer(t)
	defer srv.Close()
	p := newTestXinssl(srv.URL)
	ctx := context.Background()

	res, err := p.Provision(ctx, plugin.ProvisionRequest{
		InstanceNo: "SI-SSL-1",
		Specs:      map[string]any{"domain": " WWW.Example.com \n"},
		Extra:      map[string]any{"mode": "free", "brand": "letsencrypt", "validate": "file"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if res.ExternalID != "free:42" {
		t.Fatalf("external id = %q", res.ExternalID)
	}
	if res.Status != "provisioning" {
		t.Fatalf("status = %q", res.Status)
	}
	if res.AccessInfo["challenge"] == nil {
		t.Fatalf("challenge should be in access info: %v", res.AccessInfo)
	}
	b := (*bodies)[0]
	if b["domain"] != "www.example.com" || b["brand"] != "letsencrypt" || b["validate"] != "file" {
		t.Fatalf("unexpected create payload: %v", b)
	}
	if _, has := b["days"]; has {
		t.Fatalf("free order must not send days: %v", b)
	}

	ref := plugin.ResourceRef{ExternalID: res.ExternalID}
	st, err := p.QueryStatus(ctx, ref)
	if err != nil || st.Status != "provisioning" {
		t.Fatalf("query status: %v %v", st, err)
	}
	ch, err := p.SSLChallenge(ctx, ref)
	if err != nil || ch["host"] != "_acme-challenge.www.example.com" {
		t.Fatalf("challenge: %v %v", ch, err)
	}
	o, err := p.SSLVerify(ctx, ref)
	if err != nil || o.Status != plugin.SSLStatusIssued {
		t.Fatalf("verify: %v %v", o, err)
	}
	st, _ = p.QueryStatus(ctx, ref)
	if st.Status != "running" {
		t.Fatalf("after issue status = %q", st.Status)
	}
	cert, err := p.SSLCertificate(ctx, ref)
	if err != nil || !strings.HasPrefix(cert.Certificate, "-----BEGIN CERTIFICATE") || cert.PrivateKey == "" {
		t.Fatalf("certificate: %+v %v", cert, err)
	}
	zip, err := p.SSLDownload(ctx, ref)
	if err != nil || !strings.HasPrefix(string(zip), "PK") {
		t.Fatalf("download: %q %v", zip, err)
	}
	// 已签发：Terminate 不打 cancel，直接成功
	if err := p.Terminate(ctx, ref, "unsubscribe"); err != nil {
		t.Fatalf("terminate issued: %v", err)
	}
	for _, c := range *calls {
		if strings.HasSuffix(c, "/cancel") {
			t.Fatalf("issued cert must not be cancelled: %v", *calls)
		}
	}
}

func TestXinsslPaidFlow(t *testing.T) {
	srv, calls, bodies := newXinsslServer(t)
	defer srv.Close()
	p := newTestXinssl(srv.URL)
	ctx := context.Background()

	res, err := p.Provision(ctx, plugin.ProvisionRequest{
		Specs: map[string]any{"domain": "*.example.com, example.com", "validate": "file"},
		Extra: map[string]any{"mode": "paid", "product_id": "57", "months": "24"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if res.ExternalID != "paid:PC1001" {
		t.Fatalf("external id = %q", res.ExternalID)
	}
	b := (*bodies)[0]
	if b["validate"] != "dns" { // 通配符强制 DNS
		t.Fatalf("wildcard must force dns: %v", b)
	}
	if b["csr_mode"] != "auto" || anyToFloat(b["product_id"]) != 57 || anyToFloat(b["months"]) != 24 {
		t.Fatalf("unexpected paid payload: %v", b)
	}
	ds, _ := b["domains"].([]any)
	if len(ds) != 2 {
		t.Fatalf("domains = %v", b["domains"])
	}

	ref := plugin.ResourceRef{ExternalID: res.ExternalID}
	o, err := p.SSLOrder(ctx, ref)
	if err != nil || o.Status != plugin.SSLStatusPending || len(o.Domains) != 1 {
		t.Fatalf("order: %+v %v", o, err)
	}
	if err := p.Terminate(ctx, ref, "x"); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if (*calls)[len(*calls)-1] != "POST /api/open/v1/paid/orders/PC1001/cancel" {
		t.Fatalf("expected cancel call, got %v", *calls)
	}
	if err := p.ChangePlan(ctx, ref, nil); err == nil {
		t.Fatal("change plan should be unsupported")
	}
}

func TestXinsslValidation(t *testing.T) {
	srv, _, _ := newXinsslServer(t)
	defer srv.Close()
	p := newTestXinssl(srv.URL)
	ctx := context.Background()
	if _, err := p.Provision(ctx, plugin.ProvisionRequest{Extra: map[string]any{"mode": "free", "brand": "x"}}); err == nil {
		t.Fatal("missing domain should fail")
	}
	if _, err := p.Provision(ctx, plugin.ProvisionRequest{Specs: map[string]any{"domain": "a.com"}, Extra: map[string]any{"mode": "free"}}); err == nil {
		t.Fatal("missing brand should fail")
	}
	if _, err := p.Provision(ctx, plugin.ProvisionRequest{Specs: map[string]any{"domain": "a.com b.com"}, Extra: map[string]any{"mode": "free", "brand": "x"}}); err == nil {
		t.Fatal("free with multiple domains should fail")
	}
	if _, err := p.Provision(ctx, plugin.ProvisionRequest{Specs: map[string]any{"domain": "a.com"}, Extra: map[string]any{"mode": "paid"}}); err == nil {
		t.Fatal("paid without product_id should fail")
	}
	bad := &xinsslPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "api_key": "wrong"}}
	if _, err := bad.SSLOrder(ctx, plugin.ResourceRef{ExternalID: "free:42"}); err == nil || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("expected auth error with detail, got %v", err)
	}
}

func TestXinsslOptions(t *testing.T) {
	srv, _, _ := newXinsslServer(t)
	defer srv.Close()
	p := newTestXinssl(srv.URL)
	ctx := context.Background()
	brands, err := p.Options(ctx, "brand", nil)
	if err != nil || len(brands) != 1 || brands[0].Value != "letsencrypt" || brands[0].Label != "Let's Encrypt" {
		t.Fatalf("brands: %v %v", brands, err)
	}
	prods, err := p.Options(ctx, "product_id", nil)
	if err != nil || len(prods) != 1 || prods[0].Value != "57" || !strings.Contains(prods[0].Label, "Certum DV") {
		t.Fatalf("products: %v %v", prods, err)
	}
	// base_url 已带 /api/open/v1 也能正确拼路径
	p2 := newTestXinssl(srv.URL + "/api/open/v1/")
	if _, err := p2.Options(ctx, "brand", nil); err != nil {
		t.Fatalf("base_url with suffix: %v", err)
	}
	var _ plugin.SSLCertOperator = p
	var _ plugin.OptionSource = p
	var _ plugin.Configurable = p
}
