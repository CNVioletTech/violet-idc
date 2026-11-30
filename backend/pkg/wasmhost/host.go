// Package wasmhost 用 wazero（纯 Go，不需 cgo）在沙箱里运行 WASM 插件。
//
// 插件是一个 .wasm 文件（Go 1.25 `GOOS=wasip1 GOARCH=wasm -buildmode=c-shared` 编出来，
// 也可以是 Rust/TinyGo），没有文件系统与网络，只能调本包开放的几个宿主函数。
// 每次调用一个新实例：内存不跨请求，一个租户的数据不会留给下一个。
// 实测（host_test.go）编译缓存后每次实例化约 15ms（Go 编的 3.4MB 模块），支付/通知/验证码
// 这种每秒几次的场景不需要实例池；真到高频再加。
//
// ABI（wasm 契约 v1）：
//
//	导出 smart_alloc(size u32) -> ptr u32                      宿主要写入时先让插件分配
//	导出 smart_call(name_ptr, name_len, in_ptr, in_len) -> u64 (ptr<<32 | len)，入参与结果都是 JSON
//	导入 smart.host_http(ptr,len)->u64  smart.host_log(level,ptr,len)  smart.host_kv_get(ptr,len)->u64
//	     smart.host_kv_set(ptr,len)->i32  smart.host_now()->i64(毫秒)  smart.host_random(ptr,len)
//
// 结果 JSON：{"ok":true,"data":…} 或 {"ok":false,"message":"…"}。
package wasmhost

import (
	"context"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// 默认限制
const (
	DefaultMemoryPages = 1024 // 64MB
	DefaultTimeout     = 30 * time.Second
	// MaxConcurrentCalls 同时在跑的插件实例上限。每次调用一个新实例、每实例最多 64MB，
	// 没有这道闸的话 N 个并发支付回调就是 N × 64MB，加上清单可以把单次超时拉到 180 秒，
	// 一波并发就能把内存吃光、把请求协程占满。
	MaxConcurrentCalls = 8
	// acquireWait 等待并发槽位的最长时间；等不到就报错，别把上游请求一起拖死
	acquireWait = 5 * time.Second
)

// callSem 全局并发闸（按进程，不按插件）。
var callSem = make(chan struct{}, MaxConcurrentCalls)

// Runtime 进程内唯一的 wazero 运行时 + 编译缓存。
type Runtime struct {
	rt      wazero.Runtime
	mu      sync.Mutex
	modules map[string]*Module // sha256 → 已编译模块
}

var (
	defaultRT     *Runtime
	defaultRTOnce sync.Once
)

// Default 全局运行时。
func Default() *Runtime {
	defaultRTOnce.Do(func() {
		defaultRT = New(context.Background())
	})
	return defaultRT
}

// New 新建运行时（测试可各自建一个）。
func New(ctx context.Context) *Runtime {
	cfg := wazero.NewRuntimeConfig().WithMemoryLimitPages(DefaultMemoryPages).WithCloseOnContextDone(true)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	wasi_snapshot_preview1.MustInstantiate(ctx, rt)
	if _, err := instantiateHostModule(ctx, rt); err != nil {
		panic("wasmhost: host module: " + err.Error())
	}
	return &Runtime{rt: rt, modules: map[string]*Module{}}
}

// Close 释放。
func (r *Runtime) Close(ctx context.Context) error { return r.rt.Close(ctx) }

// Module 一个已编译的插件模块。
type Module struct {
	rt       *Runtime
	compiled wazero.CompiledModule
	SHA256   string
	Size     int
}

// Compile 编译（同一份字节只编一次）。
func (r *Runtime) Compile(ctx context.Context, wasm []byte) (*Module, error) {
	sum := sha256.Sum256(wasm)
	key := hex.EncodeToString(sum[:])
	r.mu.Lock()
	if m, ok := r.modules[key]; ok {
		r.mu.Unlock()
		return m, nil
	}
	r.mu.Unlock()
	cm, err := r.rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, fmt.Errorf("wasm 编译失败: %w", err)
	}
	// 必须有两个导出
	for _, name := range []string{"smart_alloc", "smart_call"} {
		if cm.ExportedFunctions()[name] == nil {
			_ = cm.Close(ctx)
			return nil, fmt.Errorf("wasm 缺少导出函数 %s（不是紫薇 IDC 业务管理系统的插件，或 SDK 版本不对）", name)
		}
	}
	m := &Module{rt: r, compiled: cm, SHA256: key, Size: len(wasm)}
	r.mu.Lock()
	r.modules[key] = m
	r.mu.Unlock()
	return m, nil
}

// Release 从缓存里去掉并关闭（删除插件时）。
func (r *Runtime) Release(ctx context.Context, m *Module) {
	if m == nil {
		return
	}
	r.mu.Lock()
	delete(r.modules, m.SHA256)
	r.mu.Unlock()
	_ = m.compiled.Close(ctx)
}

// Result 插件返回的结果信封。
type Result struct {
	OK      bool                   `json:"ok"`
	Message string                 `json:"message"`
	Data    sonic.NoCopyRawMessage `json:"data"`
}

// Call 起一个实例，调 smart_call(name, input)，返回结果 JSON。
// env 决定这次调用能访问哪些域名、用哪个 kv 命名空间、日志前缀。
func (m *Module) Call(ctx context.Context, env *Env, name string, input []byte) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	timeout := env.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	// 并发闸：见 MaxConcurrentCalls
	acquireCtx, cancelAcquire := context.WithTimeout(ctx, acquireWait)
	select {
	case callSem <- struct{}{}:
		cancelAcquire()
		defer func() { <-callSem }()
	case <-acquireCtx.Done():
		cancelAcquire()
		return nil, fmt.Errorf("wasm 插件并发已满（上限 %d），请稍后重试", MaxConcurrentCalls)
	}
	ctx, cancel := context.WithTimeout(withEnv(ctx, env), timeout)
	defer cancel()
	// _initialize：wasip1 c-shared（reactor）模块的初始化入口，不是 _start
	//
	// WithRandSource 必须显式给 crypto/rand：wazero 传 nil 不是"用系统随机源"，
	// 而是落到一个固定种子（42）的确定性伪随机——插件用语言标准库随机数生成的
	// 幂等号、回调 state、一次性 token、AES 初始向量会在所有部署上完全相同、可预测。
	mod, err := m.rt.rt.InstantiateModule(ctx, m.compiled, wazero.NewModuleConfig().
		WithName("").WithStartFunctions("_initialize").WithSysWalltime().WithSysNanotime().WithRandSource(crand.Reader))
	if err != nil {
		return nil, fmt.Errorf("wasm 实例化失败: %w", err)
	}
	defer mod.Close(ctx)

	alloc := mod.ExportedFunction("smart_alloc")
	call := mod.ExportedFunction("smart_call")
	namePtr, err := writeBytes(ctx, mod, alloc, []byte(name))
	if err != nil {
		return nil, err
	}
	inPtr, err := writeBytes(ctx, mod, alloc, input)
	if err != nil {
		return nil, err
	}
	res, err := call.Call(ctx, uint64(namePtr), uint64(len(name)), uint64(inPtr), uint64(len(input)))
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("wasm 插件 %s 执行超时（%s）", name, timeout)
		}
		return nil, fmt.Errorf("wasm 插件 %s 执行出错: %w", name, err)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("wasm 插件 %s 没有返回值", name)
	}
	ptr, size := uint32(res[0]>>32), uint32(res[0])
	out, ok := mod.Memory().Read(ptr, size)
	if !ok {
		return nil, fmt.Errorf("wasm 插件 %s 返回的内存范围非法", name)
	}
	var r Result
	if err := sonic.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("wasm 插件 %s 返回的不是结果信封: %s", name, truncate(out))
	}
	return &r, nil
}

// CallInto 调用并把 data 解进 out；插件 ok=false 时把 message 原话作为 error。
func (m *Module) CallInto(ctx context.Context, env *Env, name string, input any, out any) error {
	raw, err := sonic.Marshal(input)
	if err != nil {
		return err
	}
	r, err := m.Call(ctx, env, name, raw)
	if err != nil {
		return err
	}
	if !r.OK {
		return fmt.Errorf("插件 %s 失败: %s", name, r.Message)
	}
	if out == nil || len(r.Data) == 0 || string(r.Data) == "null" {
		return nil
	}
	if err := sonic.Unmarshal(r.Data, out); err != nil {
		return fmt.Errorf("插件 %s 的 data 形状不对: %v", name, err)
	}
	return nil
}

func writeBytes(ctx context.Context, mod api.Module, alloc api.Function, b []byte) (uint32, error) {
	if len(b) == 0 {
		return 0, nil
	}
	res, err := alloc.Call(ctx, uint64(len(b)))
	if err != nil || len(res) == 0 {
		return 0, fmt.Errorf("smart_alloc 失败: %v", err)
	}
	ptr := uint32(res[0])
	if !mod.Memory().Write(ptr, b) {
		return 0, errors.New("写入 wasm 内存失败")
	}
	return ptr, nil
}

func truncate(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "…"
	}
	return string(b)
}
