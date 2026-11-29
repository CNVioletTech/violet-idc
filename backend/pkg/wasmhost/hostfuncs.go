package wasmhost

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"

	"github.com/bytedance/sonic"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// 宿主开放给插件的能力，故意小：插件没有 socket、文件、环境变量。

const maxHostRespBytes = 4 << 20

func instantiateHostModule(ctx context.Context, rt wazero.Runtime) (api.Module, error) {
	return rt.NewHostModuleBuilder("smart").
		NewFunctionBuilder().WithFunc(hostHTTP).Export("host_http").
		NewFunctionBuilder().WithFunc(hostLog).Export("host_log").
		NewFunctionBuilder().WithFunc(hostKVGet).Export("host_kv_get").
		NewFunctionBuilder().WithFunc(hostKVSet).Export("host_kv_set").
		NewFunctionBuilder().WithFunc(hostNow).Export("host_now").
		NewFunctionBuilder().WithFunc(hostRandom).Export("host_random").
		Instantiate(ctx)
}

// readMem 读插件内存里的一段。
func readMem(m api.Module, ptr, size uint32) []byte {
	b, ok := m.Memory().Read(ptr, size)
	if !ok {
		return nil
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

// writeResult 把结果写进插件内存（让插件分配），返回 ptr<<32|len。
func writeResult(ctx context.Context, m api.Module, b []byte) uint64 {
	if len(b) == 0 {
		return 0
	}
	alloc := m.ExportedFunction("smart_alloc")
	if alloc == nil {
		return 0
	}
	res, err := alloc.Call(ctx, uint64(len(b)))
	if err != nil || len(res) == 0 {
		return 0
	}
	ptr := uint32(res[0])
	if !m.Memory().Write(ptr, b) {
		return 0
	}
	return uint64(ptr)<<32 | uint64(len(b))
}

func writeJSON(ctx context.Context, m api.Module, v any) uint64 {
	b, _ := sonic.Marshal(v)
	return writeResult(ctx, m, b)
}

// ---- host_http ----

type httpReq struct {
	Method         string            `json:"method"`
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers"`
	BodyBase64     string            `json:"body_base64"`
	TimeoutSeconds int               `json:"timeout_seconds"`
}

type httpResp struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	BodyBase64 string            `json:"body_base64"`
	Error      string            `json:"error,omitempty"`
}

func hostAllowed(env *Env, host string) bool {
	host = strings.ToLower(host)
	for _, a := range env.AllowHosts {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" {
			continue
		}
		// 不认 "*"：清单校验已拒绝通配符，这里再守一道
		if a == host || (strings.HasPrefix(a, ".") && strings.HasSuffix(host, a)) {
			return true
		}
	}
	return false
}

func hostHTTP(ctx context.Context, m api.Module, ptr, size uint32) uint64 {
	env := envOf(ctx)
	var req httpReq
	if err := sonic.Unmarshal(readMem(m, ptr, size), &req); err != nil {
		return writeJSON(ctx, m, httpResp{Error: "host_http: 请求不是合法 JSON"})
	}
	u, err := url.Parse(req.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return writeJSON(ctx, m, httpResp{Error: "host_http: url 必须是 http(s) 绝对地址"})
	}
	if !hostAllowed(env, u.Hostname()) {
		return writeJSON(ctx, m, httpResp{Error: fmt.Sprintf("host_http: 域名 %s 不在插件清单的 host_allow 里", u.Hostname())})
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	body, _ := base64.StdEncoding.DecodeString(req.BodyBase64)
	timeout := 20 * time.Second
	if req.TimeoutSeconds > 0 && req.TimeoutSeconds <= 60 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(hctx, method, req.URL, bytes.NewReader(body))
	if err != nil {
		return writeJSON(ctx, m, httpResp{Error: "host_http: " + err.Error()})
	}
	for k, v := range req.Headers {
		hr.Header.Set(k, v)
	}
	client := env.HTTPClient
	if client == nil {
		// 解析一次域名、过出站黑名单、把解析出的 IP 钉死到连接上（防 SSRF 与 DNS rebinding）。
		// AllowPrivate（本地联调）只是不拦内网网段，仍然钉 IP、仍然不跟随重定向。
		// 此前生产分支传的是空 IP 列表，而空列表在 SafeTransport 里的语义是"拒绝一切连接"——
		// 非本地环境下插件的每一次出网都失败。
		ips, err := httpx.ResolveHost(hctx, u.Hostname(), env.AllowPrivate)
		if err != nil {
			if !env.AllowPrivate && net.ParseIP(u.Hostname()) != nil {
				return writeJSON(ctx, m, httpResp{Error: "host_http: 不允许访问内网地址"})
			}
			return writeJSON(ctx, m, httpResp{Error: "host_http: " + err.Error()})
		}
		gc := httpx.GuardedClient(timeout, ips)
		defer gc.CloseIdleConnections()
		client = gc
	}
	resp, err := client.Do(hr)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return writeJSON(ctx, m, httpResp{Error: "host_http: 请求超时"})
		}
		return writeJSON(ctx, m, httpResp{Error: "host_http: " + err.Error()})
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxHostRespBytes))
	hdr := map[string]string{}
	for k := range resp.Header {
		hdr[k] = resp.Header.Get(k)
	}
	return writeJSON(ctx, m, httpResp{Status: resp.StatusCode, Headers: hdr, BodyBase64: base64.StdEncoding.EncodeToString(data)})
}

// ---- host_log ----

func hostLog(ctx context.Context, m api.Module, level, ptr, size uint32) {
	env := envOf(ctx)
	if env.Log == nil {
		return
	}
	msg := sanitizeLog(string(readMem(m, ptr, size)))
	lv := "info"
	switch level {
	case 0:
		lv = "debug"
	case 2:
		lv = "warn"
	case 3:
		lv = "error"
	}
	env.Log(lv, msg)
}

// sanitizeLog 插件日志只保留可打印字符：换行/回车/控制字符一律换成空格，
// 免得插件伪造出"另一行日志"；按字符（不是字节）截到 2000。
func sanitizeLog(s string) string {
	r := []rune(strings.Map(func(c rune) rune {
		if c < 0x20 || c == 0x7f {
			return ' '
		}
		return c
	}, s))
	if len(r) > 2000 {
		return string(r[:2000]) + "…"
	}
	return string(r)
}

// kv 的 TTL 边界：插件写的 ttl 秒数不能无上限（0 与超大值都会变成"永不过期"，
// 行只增不减；超过约 292 年还会让 time.Duration 溢出成负数）。
const (
	MaxKVTTL     = 30 * 24 * time.Hour
	DefaultKVTTL = MaxKVTTL
)

func kvTTL(sec int) time.Duration {
	if sec <= 0 {
		return DefaultKVTTL
	}
	maxSec := int(MaxKVTTL / time.Second)
	if sec > maxSec {
		sec = maxSec
	}
	return time.Duration(sec) * time.Second
}

// ---- kv ----

func hostKVGet(ctx context.Context, m api.Module, ptr, size uint32) uint64 {
	env := envOf(ctx)
	key := string(readMem(m, ptr, size))
	if env.KV == nil || key == "" || len(key) > 256 {
		return writeJSON(ctx, m, map[string]any{"found": false})
	}
	v, ok, err := env.KV.Get(ctx, env.Plugin+":"+key)
	if err != nil || !ok {
		return writeJSON(ctx, m, map[string]any{"found": false})
	}
	return writeJSON(ctx, m, map[string]any{"found": true, "value": v})
}

func hostKVSet(ctx context.Context, m api.Module, ptr, size uint32) int32 {
	env := envOf(ctx)
	var in struct {
		Key   string `json:"key"`
		Value string `json:"value"`
		TTL   int    `json:"ttl"`
	}
	if err := sonic.Unmarshal(readMem(m, ptr, size), &in); err != nil || in.Key == "" || len(in.Key) > 256 || len(in.Value) > 64<<10 {
		return 1
	}
	if env.KV == nil {
		return 2
	}
	if err := env.KV.Set(ctx, env.Plugin+":"+in.Key, in.Value, kvTTL(in.TTL)); err != nil {
		return 3
	}
	return 0
}

// ---- now / random ----

func hostNow(ctx context.Context) int64 { return time.Now().UnixMilli() }

func hostRandom(ctx context.Context, m api.Module, ptr, size uint32) {
	if size == 0 || size > 4096 {
		return
	}
	b := make([]byte, size)
	_, _ = crand.Read(b)
	m.Memory().Write(ptr, b)
}
