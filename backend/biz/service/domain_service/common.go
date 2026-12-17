// Package domain_service 域名业务：查询、定价、持有人模板与实名、统一购物车里的域名行、
// 订单履约（逐个向上游提交、轮询、失败退款 / 余额不足挂起）、续费与自动续费、
// 转入、过户、赎回、DNS 与解析记录、到期提醒、管理端。
//
// 上游是「注册商」插件（pkg/plugin/registrar.go）；接口文档 docs/domain-api.md，
// 驱动文档 docs/registrar-plugin.md。商业版功能：整个包随 internal/app/domain_module.go 一起
// 用 build tag 剔除，核心代码只留几个通用挂点（购物车非商品行、履约器、退款、通知事件、启用闸门）。
package domain_service

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
)

// Err 带业务码的错误。Detail 拼在文案后面给用户看（utils.ErrorDetail），Data 原样回给前端。
type Err struct {
	Code   int
	Detail string
	Data   any
}

func (e *Err) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("domain: code=%d %s", e.Code, e.Detail)
	}
	return fmt.Sprintf("domain: code=%d", e.Code)
}

func fail(c int) *Err { return &Err{Code: c} }

func failf(c int, format string, args ...any) *Err {
	return &Err{Code: c, Detail: fmt.Sprintf(format, args...)}
}

func failData(c int, data any) *Err { return &Err{Code: c, Data: data} }

// Actor 操作人。
type Actor struct {
	Type string // system / user / admin
	ID   int64
}

var (
	ActorSystem = Actor{Type: "system"}
)

// UserActor / AdminActor 构造操作人。
func UserActor(userID int64) Actor   { return Actor{Type: "user", ID: userID} }
func AdminActor(adminID int64) Actor { return Actor{Type: "admin", ID: adminID} }

func dbReady() bool { return globals.DB != nil && globals.DB.Pool != nil }

func isProduction() bool {
	return globals.Cfg != nil && strings.EqualFold(globals.Cfg.Project.Env, "production")
}

// randHex n 字节的随机十六进制串。
func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		binary.BigEndian.PutUint64(b[:8], uint64(time.Now().UnixNano()))
	}
	return hex.EncodeToString(b)
}

// newTaskNo 任务号：DT + 毫秒 + 6 位随机。它也是上游幂等键的前缀。
func newTaskNo() string {
	return fmt.Sprintf("DT%d%s", time.Now().UnixMilli(), randHex(3))
}

// newOrderNo 域名续费/赎回单号：D + 毫秒 + 租户后 3 位 + 4 位随机。
func newOrderNo(tenantID int64) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("D%d%03d%04d", time.Now().UnixMilli(), tenantID%1000, binary.BigEndian.Uint64(b[:])%10000)
}

// toMap 把 jsonb 扫出来的 any 统一成 map。
func toMap(v any) map[string]any {
	switch t := v.(type) {
	case nil:
		return map[string]any{}
	case map[string]any:
		return t
	case string:
		m := map[string]any{}
		_ = sonic.UnmarshalString(t, &m)
		return m
	case []byte:
		m := map[string]any{}
		_ = sonic.Unmarshal(t, &m)
		return m
	}
	raw, err := sonic.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	m := map[string]any{}
	_ = sonic.Unmarshal(raw, &m)
	return m
}

func toStrings(v any) []string {
	switch t := v.(type) {
	case nil:
		return []string{}
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		var out []string
		if sonic.UnmarshalString(t, &out) == nil {
			return out
		}
	}
	raw, _ := sonic.Marshal(v)
	var out []string
	_ = sonic.Unmarshal(raw, &out)
	if out == nil {
		out = []string{}
	}
	return out
}

func strOf(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return fmt.Sprintf("%v", v)
	case int64:
		return fmt.Sprintf("%d", v)
	case int:
		return fmt.Sprintf("%d", v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	}
	return ""
}

func intOf(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case string:
		var n int
		_, _ = fmt.Sscanf(strings.TrimSpace(v), "%d", &n)
		return n
	}
	return 0
}

func int64Of(m map[string]any, key string) int64 {
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case string:
		var n int64
		_, _ = fmt.Sscanf(strings.TrimSpace(v), "%d", &n)
		return n
	}
	return 0
}

func boolOf(m map[string]any, key string) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v == "1" || strings.EqualFold(v, "true")
	}
	return false
}

func jsonStr(v any) string {
	s, err := sonic.MarshalString(v)
	if err != nil {
		return "{}"
	}
	return s
}

// ok 业务成功码。
const ok = code.Success

// bg 脱离请求生命周期的上下文（异步踢任务、发通知）。
func bg(ctx context.Context) context.Context { return context.WithoutCancel(ctx) }
