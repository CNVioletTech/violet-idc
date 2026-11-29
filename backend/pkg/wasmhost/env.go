package wasmhost

import (
	"context"
	"net/http"
	"time"
)

// KV 插件的小型持久化（一次性验证码 token、汇率快照、幂等记录）。按插件隔离由实现方保证。
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
}

// Env 一次调用的宿主环境。
type Env struct {
	// Plugin 插件标识，日志前缀与 kv 命名空间
	Plugin string
	// AllowHosts host_http 允许访问的域名（精确匹配，或 ".example.com" 匹配子域）。空 = 一律拒绝。
	AllowHosts []string
	// AllowPrivate 允许访问内网/回环地址（只给本地联调与测试）
	AllowPrivate bool
	// HTTPClient 测试可替换；nil 用带超时的默认客户端
	HTTPClient *http.Client
	KV         KV
	Timeout    time.Duration
	// Log 日志回调；nil 丢弃
	Log func(level, msg string)
}

type envKey struct{}

func withEnv(ctx context.Context, e *Env) context.Context { return context.WithValue(ctx, envKey{}, e) }

func envOf(ctx context.Context) *Env {
	if e, ok := ctx.Value(envKey{}).(*Env); ok && e != nil {
		return e
	}
	return &Env{}
}

// MemKV 内存 kv（测试与 plugin-check 用）。
type MemKV struct {
	m map[string]memEntry
}

type memEntry struct {
	v   string
	exp time.Time
}

// NewMemKV 新建。
func NewMemKV() *MemKV { return &MemKV{m: map[string]memEntry{}} }

func (k *MemKV) Get(_ context.Context, key string) (string, bool, error) {
	e, ok := k.m[key]
	if !ok || (!e.exp.IsZero() && time.Now().After(e.exp)) {
		return "", false, nil
	}
	return e.v, true, nil
}

func (k *MemKV) Set(_ context.Context, key, value string, ttl time.Duration) error {
	e := memEntry{v: value}
	if ttl > 0 {
		e.exp = time.Now().Add(ttl)
	}
	k.m[key] = e
	return nil
}
