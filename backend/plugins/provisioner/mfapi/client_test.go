package mfapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestEncodeForm_NestedBracketSyntax(t *testing.T) {
	v := EncodeForm(map[string]any{
		"product_id":     7,
		"qty":            1,
		"config_options": map[string]any{"cpu": 2, "memory": "2048", "nested": map[string]any{"a": true}},
		"positions":      []any{0},
		"empty":          nil,
		"flt":            1.5,
	})
	got := v.Encode()
	// url.Values.Encode 按键排序；方括号会被转义
	want := "config_options%5Bcpu%5D=2&config_options%5Bmemory%5D=2048&config_options%5Bnested%5D%5Ba%5D=1&empty=&flt=1.5&positions%5B0%5D=0&product_id=7&qty=1"
	if got != want {
		t.Fatalf("EncodeForm =\n %s\nwant\n %s", got, want)
	}
}

func TestToIntToString(t *testing.T) {
	if ToInt("12") != 12 || ToInt(12.0) != 12 || ToInt("1.9") != 1 || ToInt("x") != 0 || ToInt(nil) != 0 {
		t.Fatal("ToInt")
	}
	if ToString(12.0) != "12" || ToString(1.25) != "1.25" || ToString(true) != "1" || ToString(nil) != "" {
		t.Fatal("ToString")
	}
	if Lookup(map[string]any{"a": map[string]any{"b": "c"}}, "a", "b") != "c" || Lookup(map[string]any{"a": 1}, "a", "b") != nil {
		t.Fatal("Lookup")
	}
}

// newFakeUpstream 一个最小的 v10 风格上游：/api/v1/auth 换 jwt，其余要 Bearer。
func newFakeUpstream(t *testing.T, kind Kind) (*httptest.Server, *[]string, *int) {
	t.Helper()
	calls := []string{}
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/auth" || r.URL.Path == "/zjmf_api_login" {
			if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Errorf("login content-type = %q", r.Header.Get("Content-Type"))
			}
			logins++
			if form.Get("username") != "buyer" || form.Get("password") != "tok" {
				_, _ = w.Write([]byte(`{"status":400,"msg":"api_account_or_password_error"}`))
				return
			}
			if kind == KindFinance {
				_, _ = w.Write([]byte(`{"status":200,"msg":"ok","jwt":"J` + strings.Repeat("x", logins) + `"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":200,"msg":"ok","data":{"jwt":"J` + strings.Repeat("x", logins) + `"}}`))
			return
		}
		auth := r.Header.Get("Authorization")
		// 第一枚令牌 "Jx" 立刻失效，逼客户端重登一次
		if auth != "Bearer Jxx" {
			_, _ = w.Write([]byte(`{"status":401,"msg":"expired"}`))
			return
		}
		switch r.URL.Path {
		case "/console/v1/echo":
			_, _ = w.Write([]byte(`{"status":200,"msg":"ok","data":{"got":"` + form.Get("k[a]") + `","q":"` + r.URL.Query().Get("x") + `"}}`))
		case "/console/v1/fail":
			_, _ = w.Write([]byte(`{"status":400,"msg":"上游原话"}`))
		case "/console/v1/html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html>`))
		case "/console/v1/500":
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"status":500}`))
		default:
			_, _ = w.Write([]byte(`{"status":404,"msg":"no"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &logins
}

func TestClient_LoginReloginAndEnvelope(t *testing.T) {
	old := replayWindow
	replayWindow = 10 * time.Millisecond
	t.Cleanup(func() { replayWindow = old })

	srv, calls, logins := newFakeUpstream(t, KindV10)
	c := &Client{Kind: KindV10, BaseURL: srv.URL + "/", Username: "buyer", Password: "tok"}
	ctx := context.Background()

	resp, err := c.Call(ctx, http.MethodPost, "/console/v1/echo", map[string]any{"k": map[string]any{"a": "v"}})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !resp.OK() || resp.Str("data", "got") != "v" {
		t.Fatalf("resp = %+v", resp.Raw)
	}
	if *logins != 2 {
		t.Fatalf("应当登录两次（首枚令牌被拒后重登），实际 %d 次；calls=%v", *logins, *calls)
	}
	// GET 参数进查询串
	resp, err = c.Call(ctx, http.MethodGet, "console/v1/echo", map[string]any{"x": "1"})
	if err != nil || resp.Str("data", "q") != "1" {
		t.Fatalf("GET query: err=%v resp=%+v", err, resp)
	}
	// 业务失败不是 error，原话在 Msg
	resp, err = c.Call(ctx, http.MethodPost, "console/v1/fail", nil)
	if err != nil || resp.OK() || resp.Msg != "上游原话" {
		t.Fatalf("business failure: err=%v resp=%+v", err, resp)
	}
	if e := resp.Error("x"); !strings.Contains(e.Error(), "上游原话") {
		t.Fatalf("Error() 应带上游原话: %v", e)
	}
	// 非 JSON / 非 200 都是 error
	if _, err := c.Call(ctx, http.MethodGet, "console/v1/html", nil); err == nil {
		t.Fatal("html 响应应报错")
	}
	if _, err := c.Call(ctx, http.MethodGet, "console/v1/500", nil); err == nil || !strings.Contains(err.Error(), "http 500") {
		t.Fatalf("http 500 应报错: %v", err)
	}
	// 登录失败
	bad := &Client{Kind: KindV10, BaseURL: srv.URL, Username: "buyer", Password: "wrong"}
	if _, err := bad.Call(ctx, http.MethodGet, "console/v1/echo", nil); err == nil {
		t.Fatal("错误密钥应登录失败")
	}
}

func TestClient_FinanceLoginTopLevelJWT(t *testing.T) {
	srv, _, logins := newFakeUpstream(t, KindFinance)
	c := &Client{Kind: KindFinance, BaseURL: srv.URL, Username: "buyer", Password: "tok"}
	if err := c.Login(context.Background()); err != nil {
		t.Fatalf("finance login: %v", err)
	}
	if *logins != 1 || c.jwt != "Jx" {
		t.Fatalf("finance login 应取顶层 jwt: logins=%d jwt=%q", *logins, c.jwt)
	}
}

func TestClient_RetriesOnceWhenUpstreamRejectsRepeat(t *testing.T) {
	old := SetReplayWindowForTest(0)
	t.Cleanup(func() { SetReplayWindowForTest(old) })
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/api/v1/auth" {
			_, _ = w.Write([]byte(`{"status":200,"data":{"jwt":"J"}}`))
			return
		}
		if hits == 2 {
			_, _ = w.Write([]byte(`{"status":400,"msg":"重复请求"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":200,"msg":"ok"}`))
	}))
	t.Cleanup(srv.Close)
	c := &Client{Kind: KindV10, BaseURL: srv.URL, Username: "u", Password: "p"}
	resp, err := c.Call(context.Background(), http.MethodPost, "console/v1/x", map[string]any{"a": 1})
	if err != nil || !resp.OK() {
		t.Fatalf("撞防重后应自动重发一次并成功: err=%v resp=%+v", err, resp)
	}
	if hits != 3 { // 登录 + 被拒 + 重发
		t.Fatalf("hits = %d", hits)
	}
}

func TestClient_ReplayWindowDelaysIdenticalBody(t *testing.T) {
	old := replayWindow
	oldMargin := replayMargin
	replayWindow, replayMargin = 120*time.Millisecond, 0
	t.Cleanup(func() { replayWindow, replayMargin = old, oldMargin })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":200}`))
	}))
	t.Cleanup(srv.Close)
	c := &Client{Kind: KindV10, BaseURL: srv.URL}
	ctx := context.Background()
	start := time.Now()
	if _, err := c.CallNoAuth(ctx, http.MethodPost, "a", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CallNoAuth(ctx, http.MethodPost, "a", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Fatalf("相同请求体应被错开 ≥ 窗口，实际间隔 %v", d)
	}
	// 不同请求体不等待
	start = time.Now()
	if _, err := c.CallNoAuth(ctx, http.MethodPost, "a", map[string]any{"x": 2}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 80*time.Millisecond {
		t.Fatalf("不同请求体不应等待，实际 %v", d)
	}
}

func TestClient_BaseURLValidation(t *testing.T) {
	c := &Client{Kind: KindV10, BaseURL: "ftp://x"}
	if _, err := c.CallNoAuth(context.Background(), http.MethodGet, "a", nil); err == nil {
		t.Fatal("非 http(s) 地址应拒绝")
	}
	c = &Client{Kind: KindV10}
	if _, err := c.CallNoAuth(context.Background(), http.MethodGet, "a", nil); err == nil {
		t.Fatal("空地址应拒绝")
	}
}
