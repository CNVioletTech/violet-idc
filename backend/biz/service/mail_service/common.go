// Package mail_service 企业邮箱业务：版本与定价、统一购物车里的邮箱行、订单履约（先买后绑定域名、
// 逐个向上游提交、轮询、失败退款 / 余额不足挂起）、续费与自动续费、加用户与升级版本（按剩余时间折算）、
// 绑定 / 换绑域名、重置管理员密码、解析记录（域名在本平台时一键添加）、到期提醒、管理端。
//
// 上游是「邮箱服务商」插件（pkg/plugin/mailprovider.go）；接口文档 docs/mail-api.md，
// 驱动文档 docs/mail-provider-plugin.md。商业版功能：整个包随 internal/app/mail_module.go 一起
// 用 build tag 剔除，核心代码只用通用挂点（购物车非商品行、履约器、退款、通知事件、产品线、搜索）。
package mail_service

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"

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
		return fmt.Sprintf("mail: code=%d %s", e.Code, e.Detail)
	}
	return fmt.Sprintf("mail: code=%d", e.Code)
}

func fail(c int) *Err { return &Err{Code: c} }

func failf(c int, format string, args ...any) *Err {
	return &Err{Code: c, Detail: fmt.Sprintf(format, args...)}
}

// Actor 操作人。
type Actor struct {
	Type string // system / user / admin
	ID   int64
}

// ActorSystem 系统任务。
var ActorSystem = Actor{Type: "system"}

// UserActor / AdminActor 构造操作人。
func UserActor(userID int64) Actor   { return Actor{Type: "user", ID: userID} }
func AdminActor(adminID int64) Actor { return Actor{Type: "admin", ID: adminID} }

func dbReady() bool { return globals.DB != nil && globals.DB.Pool != nil }

func isProduction() bool {
	return globals.Cfg != nil && strings.EqualFold(globals.Cfg.Project.Env, "production")
}

// nowFn 时间来源（测试可替换）。
var nowFn = time.Now

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		binary.BigEndian.PutUint64(b[:8], uint64(time.Now().UnixNano()))
	}
	return hex.EncodeToString(b)
}

// newTaskNo 任务号：MT + 毫秒 + 6 位随机。它也是上游幂等键的前缀。
func newTaskNo() string { return fmt.Sprintf("MT%d%s", time.Now().UnixMilli(), randHex(3)) }

// newOrderNo 续费 / 加用户 / 升级单号：M + 毫秒 + 租户后 3 位 + 4 位随机。
func newOrderNo(tenantID int64) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("M%d%03d%04d", time.Now().UnixMilli(), tenantID%1000, binary.BigEndian.Uint64(b[:])%10000)
}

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

func strOf(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	case bool:
		return strconv.FormatBool(v)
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
		n, _ := strconv.Atoi(strings.TrimSpace(v))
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
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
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

func itoa(n int) string { return strconv.Itoa(n) }

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func nonEmpty(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func dedupIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func clampPage(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	return page, limit
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

func dateOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// bg 脱离请求生命周期的上下文（异步踢任务、发通知）。
func bg(ctx context.Context) context.Context { return context.WithoutCancel(ctx) }

// tenantNames 租户展示名（管理端列表用）。
func tenantNames(ctx context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 || !dbReady() {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, name FROM tenants WHERE id = ANY($1)`, dedupIDs(ids))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if rows.Scan(&id, &name) == nil {
			out[id] = name
		}
	}
	return out
}
