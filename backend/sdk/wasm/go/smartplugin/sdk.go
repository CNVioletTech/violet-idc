//go:build wasip1

package smartplugin

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"unsafe"
)

// ---- 宿主导入 ----

//go:wasmimport smart host_http
func hostHTTP(ptr, size uint32) uint64

//go:wasmimport smart host_log
func hostLog(level, ptr, size uint32)

//go:wasmimport smart host_kv_get
func hostKVGet(ptr, size uint32) uint64

//go:wasmimport smart host_kv_set
func hostKVSet(ptr, size uint32) int32

//go:wasmimport smart host_now
func hostNow() int64

//go:wasmimport smart host_random
func hostRandom(ptr, size uint32)

// ---- 内存 ABI ----

// keep 保住最近一次交给宿主的缓冲区，防止 GC 回收。宿主保证在下一次调用前读完。
var keep [][]byte

//go:wasmexport smart_alloc
func smartAlloc(size uint32) uint32 {
	if size == 0 {
		size = 1
	}
	buf := make([]byte, size)
	keep = append(keep, buf)
	return uint32(uintptr(unsafe.Pointer(&buf[0])))
}

func bytesAt(ptr, size uint32) []byte {
	if size == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(uintptr(ptr))), size)
}

func pack(b []byte) uint64 {
	if len(b) == 0 {
		b = []byte("null")
	}
	keep = append(keep, b)
	return uint64(uintptr(unsafe.Pointer(&b[0])))<<32 | uint64(len(b))
}

func unpack(v uint64) []byte {
	ptr, size := uint32(v>>32), uint32(v)
	if size == 0 {
		return nil
	}
	out := make([]byte, size)
	copy(out, bytesAt(ptr, size))
	return out
}

// ---- 动词分发 ----

// Envelope 每次调用宿主传来的信封：后台配置 + 动词入参。
type Envelope struct {
	Config map[string]string `json:"config"`
	Args   json.RawMessage   `json:"args"`
	Ctx    map[string]any    `json:"ctx"`
}

// Bind 把 args 解进结构体。
func (e Envelope) Bind(v any) error {
	if len(e.Args) == 0 {
		return nil
	}
	return json.Unmarshal(e.Args, v)
}

// Handler 一个动词的处理函数：返回 data（会被 JSON 化）或错误（message 原话给运营看）。
type Handler func(env Envelope) (any, error)

var (
	handlers = map[string]Handler{}
	manifest any
)

// SetManifest 声明清单（与 HTTP 插件同形状，多一个 host_allow）。
func SetManifest(m any) { manifest = m }

// Handle 注册动词，如 Handle("payment/create", fn)。
func Handle(name string, h Handler) { handlers[name] = h }

//go:wasmexport smart_call
func smartCall(namePtr, nameLen, inPtr, inLen uint32) uint64 {
	// 先把宿主写进来的两段拷出来，再释放上一轮的缓冲区：清空 keep 之后这两段只靠
	// "底层数组恰好还没被 GC 回收"活着，handler 里每调一次 Log/HTTP/KVSet 都会往 keep
	// 里 append 覆盖它们（Rust SDK 就是先拷再 clear）。
	name := string(bytesAt(namePtr, nameLen))
	in := append([]byte(nil), bytesAt(inPtr, inLen)...)
	keep = keep[:0] // 上一轮的缓冲区宿主已经读完
	if name == "manifest" {
		return pack(result(manifest, nil))
	}
	h, ok := handlers[name]
	if !ok {
		return pack(result(nil, fmt.Errorf("插件未实现动词 %s", name)))
	}
	var env Envelope
	if len(in) > 0 {
		if err := json.Unmarshal(in, &env); err != nil {
			return pack(result(nil, fmt.Errorf("信封不是合法 JSON: %v", err)))
		}
	}
	data, err := safeCall(h, env)
	return pack(result(data, err))
}

func safeCall(h Handler, env Envelope) (data any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("插件 panic: %v", r)
		}
	}()
	return h(env)
}

func result(data any, err error) []byte {
	if err != nil {
		b, _ := json.Marshal(map[string]any{"ok": false, "message": err.Error()})
		return b
	}
	b, e := json.Marshal(map[string]any{"ok": true, "data": data})
	if e != nil {
		b, _ = json.Marshal(map[string]any{"ok": false, "message": "结果无法序列化: " + e.Error()})
	}
	return b
}

// ---- 宿主能力封装 ----

// HTTPRequest 发出去的请求。目标域名必须在清单 host_allow 里。
type HTTPRequest struct {
	Method         string            `json:"method"`
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers,omitempty"`
	Body           []byte            `json:"-"`
	BodyBase64     string            `json:"body_base64,omitempty"`
	TimeoutSeconds int               `json:"timeout_seconds,omitempty"`
}

// HTTPResponse 响应。
type HTTPResponse struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	BodyBase64 string            `json:"body_base64"`
	Error      string            `json:"error"`
	Body       []byte            `json:"-"`
}

// HTTP 通过宿主发 HTTP 请求。
func HTTP(req HTTPRequest) (*HTTPResponse, error) {
	if len(req.Body) > 0 {
		req.BodyBase64 = base64.StdEncoding.EncodeToString(req.Body)
	}
	b, _ := json.Marshal(req)
	keep = append(keep, b)
	out := unpack(hostHTTP(uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(len(b))))
	var resp HTTPResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, errors.New("host_http 返回无法解析")
	}
	if resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	resp.Body, _ = base64.StdEncoding.DecodeString(resp.BodyBase64)
	return &resp, nil
}

// Log 写宿主日志。level: debug / info / warn / error。
func Log(level, msg string) {
	lv := uint32(1)
	switch level {
	case "debug":
		lv = 0
	case "warn":
		lv = 2
	case "error":
		lv = 3
	}
	b := []byte(msg)
	if len(b) == 0 {
		return
	}
	keep = append(keep, b)
	hostLog(lv, uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(len(b)))
}

// KVGet 读插件自己的 kv。
func KVGet(key string) (string, bool) {
	b := []byte(key)
	if len(b) == 0 {
		return "", false
	}
	keep = append(keep, b)
	out := unpack(hostKVGet(uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(len(b))))
	var r struct {
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	_ = json.Unmarshal(out, &r)
	return r.Value, r.Found
}

// KVSet 写插件自己的 kv；ttlSeconds 0 = 不过期。
func KVSet(key, value string, ttlSeconds int) error {
	b, _ := json.Marshal(map[string]any{"key": key, "value": value, "ttl": ttlSeconds})
	keep = append(keep, b)
	switch hostKVSet(uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(len(b))) {
	case 0:
		return nil
	case 2:
		return errors.New("宿主未提供 kv")
	default:
		return errors.New("kv 写入失败（键 ≤ 256 字节、值 ≤ 64KB）")
	}
}

// NowMillis 宿主时间（毫秒）。
func NowMillis() int64 { return hostNow() }

// Random n 个随机字节。
func Random(n int) []byte {
	if n <= 0 || n > 4096 {
		return nil
	}
	b := make([]byte, n)
	hostRandom(uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(n))
	return b
}
