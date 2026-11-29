package wasmplugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/wasmhost"
)

var (
	buildOnce sync.Once
	wasmBytes []byte
	buildErr  error
)

// 用仓库里的示例插件编一个 .wasm（需要 Go 工具链能编 wasip1，本仓库 CI 一定有）。
func exampleWasm(t *testing.T) []byte {
	buildOnce.Do(func() {
		dir := t.TempDir()
		out := filepath.Join(dir, "fakepay.wasm")
		cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "../../docs/examples/wasm-plugin-go")
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
		if b, err := cmd.CombinedOutput(); err != nil {
			buildErr = err
			t.Logf("build: %s", b)
			return
		}
		wasmBytes, buildErr = os.ReadFile(out)
	})
	if buildErr != nil {
		t.Skipf("skip: build example wasm failed: %v", buildErr)
	}
	return wasmBytes
}

func TestWasmPaymentPlugin(t *testing.T) {
	ctx := context.Background()
	rt := wasmhost.New(ctx)
	defer rt.Close(ctx)
	mod, err := rt.Compile(ctx, exampleWasm(t))
	if err != nil {
		t.Fatal(err)
	}
	mf, err := ReadManifest(ctx, mod)
	if err != nil {
		t.Fatal(err)
	}
	if mf.Name != "fakepay_wasm" || mf.Type != plugin.TypePayment || len(mf.HostAllow) != 2 {
		t.Fatalf("manifest = %+v", mf)
	}
	cfg := map[string]string{"merchant_id": "m1", "api_key": "k"}
	kv := wasmhost.NewMemKV()
	var logs []string
	p, err := New(mod, mf, func(string) map[string]string { return cfg }, func() *wasmhost.Env {
		return &wasmhost.Env{KV: kv, AllowPrivate: true, Log: func(l, m string) { logs = append(logs, l+":"+m) }}
	})
	if err != nil {
		t.Fatal(err)
	}
	pp := p.(plugin.PaymentPlugin)
	if e, ok := p.(plugin.External); !ok || !e.ExternalPlugin() {
		t.Fatal("should be external")
	}
	res, err := pp.CreatePayment(ctx, plugin.PaymentRequest{OutTradeNo: "W1", Amount: "12.00", Currency: "CNY"})
	if err != nil || !strings.HasSuffix(res.PayURL, "/W1") || res.ChargedAmount != "12.00" {
		t.Fatalf("create = %+v err=%v", res, err)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "create payment W1") {
		t.Fatalf("host_log 没收到: %v", logs)
	}
	// kv 跨实例保持：query 在另一个实例里读到 create 写的单
	q, err := pp.Query(ctx, "W1")
	if err != nil || q.Paid || q.TotalAmount != "12.00" {
		t.Fatalf("query = %+v err=%v", q, err)
	}
	sum := sha256.Sum256([]byte("W1k"))
	cb, _ := json.Marshal(map[string]any{"out_trade_no": "W1", "total_amount": "12.00", "paid": true, "sign": hex.EncodeToString(sum[:])})
	n, err := pp.VerifyCallback(ctx, plugin.CallbackData{Body: cb})
	if err != nil || !n.Paid || n.OutTradeNo != "W1" {
		t.Fatalf("callback = %+v err=%v", n, err)
	}
	if q, _ := pp.Query(ctx, "W1"); !q.Paid {
		t.Fatal("回调后 query 应为已支付")
	}
	if _, err := pp.VerifyCallback(ctx, plugin.CallbackData{Body: []byte(`{"out_trade_no":"W1","sign":"bad"}`)}); err == nil || !strings.Contains(err.Error(), "验签失败") {
		t.Fatalf("伪造回调应被拒: %v", err)
	}
	// 插件的 message 原话透出
	cfg = map[string]string{}
	if _, err := pp.CreatePayment(ctx, plugin.PaymentRequest{OutTradeNo: "W2", Amount: "1.00"}); err == nil || !strings.Contains(err.Error(), "商户号未配置") {
		t.Fatalf("want 原话, got %v", err)
	}
}

func TestWasmHostHTTPAllowList(t *testing.T) {
	ctx := context.Background()
	rt := wasmhost.New(ctx)
	defer rt.Close(ctx)
	mod, err := rt.Compile(ctx, exampleWasm(t))
	if err != nil {
		t.Fatal(err)
	}
	mf, _ := ReadManifest(ctx, mod)
	var hits int
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"pay_url":"https://gw/pay/1"}`))
	}))
	defer gw.Close()
	cfg := map[string]string{"merchant_id": "m1", "api_key": "k", "gateway_url": gw.URL}
	// 1) 清单 host_allow 里没有 127.0.0.1 → 宿主拒绝出网
	p, _ := New(mod, mf, func(string) map[string]string { return cfg }, func() *wasmhost.Env {
		return &wasmhost.Env{KV: wasmhost.NewMemKV(), AllowPrivate: true}
	})
	if _, err := p.(plugin.PaymentPlugin).CreatePayment(ctx, plugin.PaymentRequest{OutTradeNo: "H1", Amount: "1.00"}); err == nil || !strings.Contains(err.Error(), "host_allow") {
		t.Fatalf("不在白名单应被拒: %v", err)
	}
	if hits != 0 {
		t.Fatal("网关不该被调到")
	}
	// 2) 环境放行 127.0.0.1 → 真的调到网关
	p2, _ := New(mod, mf, func(string) map[string]string { return cfg }, func() *wasmhost.Env {
		return &wasmhost.Env{KV: wasmhost.NewMemKV(), AllowPrivate: true, AllowHosts: []string{"127.0.0.1"}}
	})
	res, err := p2.(plugin.PaymentPlugin).CreatePayment(ctx, plugin.PaymentRequest{OutTradeNo: "H2", Amount: "1.00"})
	if err != nil || res.PayURL != "https://gw/pay/1" || hits != 1 {
		t.Fatalf("res=%+v err=%v hits=%d", res, err, hits)
	}
}

// Rust SDK 示例：本机有 cargo + wasm32-wasip1 时编一份跑同样的支付链路（没有就跳过）。
func TestRustExample(t *testing.T) {
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		if home, _ := os.UserHomeDir(); home != "" {
			cargo = filepath.Join(home, ".cargo", "bin", "cargo")
		}
	}
	dir := "../../docs/examples/wasm-plugin-rust"
	var wasm []byte
	if _, err := os.Stat(cargo); err == nil {
		cmd := exec.Command(cargo, "build", "--release", "--target", "wasm32-wasip1", "--quiet")
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err == nil {
			wasm, _ = os.ReadFile(filepath.Join(dir, "target/wasm32-wasip1/release/fakepay_rust.wasm"))
		} else {
			t.Logf("cargo build failed, fall back to testdata: %v %s", err, b)
		}
	}
	if len(wasm) == 0 {
		// 没有 cargo 的机器用预编译好的产物（与示例源码同版本），保证这条链路在 CI 上也跑
		var err error
		if wasm, err = os.ReadFile("testdata/fakepay_rust.wasm"); err != nil {
			t.Skip("skip: no rust wasm")
		}
	}
	ctx := context.Background()
	rt := wasmhost.New(ctx)
	defer rt.Close(ctx)
	mod, err := rt.Compile(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	mf, err := ReadManifest(ctx, mod)
	if err != nil || mf.Name != "fakepay_rust" {
		t.Fatalf("manifest %+v %v", mf, err)
	}
	cfg := map[string]string{"merchant_id": "m1", "api_key": "k"}
	kv := wasmhost.NewMemKV()
	p, _ := New(mod, mf, func(string) map[string]string { return cfg }, func() *wasmhost.Env { return &wasmhost.Env{KV: kv, AllowPrivate: true} })
	pp := p.(plugin.PaymentPlugin)
	res, err := pp.CreatePayment(ctx, plugin.PaymentRequest{OutTradeNo: "R1", Amount: "5.00", Currency: "USD"})
	if err != nil || !strings.HasSuffix(res.PayURL, "/R1") || res.ChargedCurrency != "USD" {
		t.Fatalf("create %+v %v", res, err)
	}
	sum := sha256.Sum256([]byte("R1k"))
	cb, _ := json.Marshal(map[string]any{"out_trade_no": "R1", "total_amount": "5.00", "paid": true, "sign": hex.EncodeToString(sum[:])})
	if n, err := pp.VerifyCallback(ctx, plugin.CallbackData{Body: cb}); err != nil || !n.Paid {
		t.Fatalf("callback %+v %v", n, err)
	}
	if q, _ := pp.Query(ctx, "R1"); !q.Paid || q.TotalAmount != "5.00" {
		t.Fatalf("query %+v", q)
	}
}

// 生产分支（AllowPrivate=false）：出网必须真的走到网络层，而不是被空的 IP 钉死列表拒掉；
// 内网字面地址仍被拦。用一个不可路由的文档网段地址 + 1 秒超时验证"确实在尝试连接"。
func TestWasmHostHTTPProductionBranch(t *testing.T) {
	ctx := context.Background()
	rt := wasmhost.New(ctx)
	defer rt.Close(ctx)
	mod, err := rt.Compile(ctx, exampleWasm(t))
	if err != nil {
		t.Fatal(err)
	}
	mf, _ := ReadManifest(ctx, mod)
	// 1) 内网地址被拦
	cfg := map[string]string{"merchant_id": "m1", "api_key": "k", "gateway_url": "http://127.0.0.1:9"}
	p, _ := New(mod, mf, func(string) map[string]string { return cfg }, func() *wasmhost.Env {
		return &wasmhost.Env{KV: wasmhost.NewMemKV(), AllowHosts: []string{"127.0.0.1", "203.0.113.1"}}
	})
	if _, err := p.(plugin.PaymentPlugin).CreatePayment(ctx, plugin.PaymentRequest{OutTradeNo: "P1", Amount: "1.00"}); err == nil || !strings.Contains(err.Error(), "内网") {
		t.Fatalf("内网地址应被拒: %v", err)
	}
	// 2) 公网地址：必须是"连不上/超时"，而不是"没有通过校验的目标地址"
	cfg["gateway_url"] = "http://203.0.113.1:9"
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err = p.(plugin.PaymentPlugin).CreatePayment(callCtx, plugin.PaymentRequest{OutTradeNo: "P2", Amount: "1.00"})
	if err == nil {
		t.Fatal("不可路由地址不应成功")
	}
	if strings.Contains(err.Error(), "没有通过校验的目标地址") {
		t.Fatalf("生产分支不应因为空的钉死列表被拒: %v", err)
	}
}
