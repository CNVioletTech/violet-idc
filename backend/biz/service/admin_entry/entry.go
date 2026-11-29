// Package admin_entry 管理后台的专属入口码。
//
// 上线后管理后台不再和用户共用 /console/login，而是走
// /console/e/<入口码>。入口码安装时随机生成，后台可改。
//
// 前缀 /e/ 不能省：前端早先用的是裸路由 /:entry([a-z0-9]{4,32})，
// 它会把 /dashboard、/finance 这类一级路径一并吃掉（长度都 ≥4），
// 未登录深链会渲染成管理员登录页且不带回跳参数。
//
// **入口码不是认证，是隐蔽。** 真正的防线是：管理员登录接口
// /v1/admin/login 只在请求带着正确入口码时才响应，否则回 404——
// 和不存在的路径一模一样，扫描器分不出来。光把前端路径藏起来没用：
// 直接 POST /v1/admin/login 照样能爆破。
//
// 入口码存在 config 表（user_visible=false），**不能**进 site_configs——
// 那张表整个通过公开的 /api/v1/site/bootstrap 返回，匿名访问官网就能读到。
package admin_entry

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	configKey = "admin.entry_code"
	// HeaderName 前端登录请求带入口码的头。
	HeaderName = "X-Admin-Entry"
	// codeLen 6 位：够隐蔽（36^6 ≈ 21 亿），又能口头传达。
	codeLen = 6
)

// 去掉容易混淆的字符（0/O、1/l/I）：入口码会出现在口头传达和手抄里。
const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"

var validCode = regexp.MustCompile(`^[a-z0-9]{4,32}$`)

var (
	mu     sync.RWMutex
	cached string
	// cachedAt 缓存时间。入口码改动极少，但改了要在一分钟内生效——
	// 管理员改完码，旧链接该失效。
	cachedAt time.Time
)

// Generate 生成一个新入口码。
func Generate() (string, error) {
	b := make([]byte, codeLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, codeLen)
	for i := range b {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out), nil
}

// Current 当前入口码。没配置时返回空串——此时 Guard 会放行，
// 避免「忘了初始化就把自己锁在外面」。安装引导会提示去生成。
func Current(ctx context.Context) string {
	mu.RLock()
	if cached != "" && time.Since(cachedAt) < time.Minute {
		v := cached
		mu.RUnlock()
		return v
	}
	mu.RUnlock()

	if globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	var v string
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(value,'') FROM config WHERE key = $1 AND deleted_at IS NULL`, configKey).Scan(&v)
	if err != nil {
		v = ""
	}
	v = strings.TrimSpace(v)
	mu.Lock()
	cached, cachedAt = v, time.Now()
	mu.Unlock()
	return v
}

// Set 设置入口码。
func Set(ctx context.Context, code string) error {
	code = strings.ToLower(strings.TrimSpace(code))
	if !validCode.MatchString(code) {
		return errors.New("入口码只能是 4-32 位小写字母或数字")
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return errors.New("数据库未就绪")
	}
	_, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, title, description, user_visible, config_group, type, created_at, updated_at)
		VALUES ($1, $2, '管理后台入口码', '管理后台的专属访问路径，/console/e/<入口码>', false, 'security', 'string', NOW(), NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
		configKey, code)
	if err != nil {
		return err
	}
	mu.Lock()
	cached, cachedAt = code, time.Now()
	mu.Unlock()
	hlog.CtxInfof(ctx, "[ADMIN-ENTRY] 入口码已更新")
	return nil
}

// EnsureInitialized 没有入口码时生成一个。在启动时调用。
//
// 返回是否新生成。新生成的码只会在日志里打印这一次——和初始密码一样，
// 不看日志就只能去后台重新生成。
func EnsureInitialized(ctx context.Context) (string, bool) {
	if v := Current(ctx); v != "" {
		return v, false
	}
	code, err := Generate()
	if err != nil {
		hlog.CtxErrorf(ctx, "[ADMIN-ENTRY] 生成入口码失败: %v", err)
		return "", false
	}
	if err := Set(ctx, code); err != nil {
		hlog.CtxErrorf(ctx, "[ADMIN-ENTRY] 保存入口码失败: %v", err)
		return "", false
	}
	return code, true
}

// Match 常量时间比较。入口码等价于"知道后台在哪"，值得防时序。
func Match(ctx context.Context, got string) bool {
	want := Current(ctx)
	if want == "" {
		// fail-closed。Current 在「配置行不存在」和「读库失败」两种情况下都返回 ""，
		// 这里放行的话，一次数据库抖动或误删 config 表里 admin.entry_code 这一行，
		// 管理后台登录接口就变成公网可直接访问 —— 与「把后台入口藏到 /console/e/<码>」
		// 的意图正好相反，而且没有任何日志会提示这件事发生过。
		//
		// EnsureInitialized 在路由注册之前跑（application.go），正常部署下这一行必然存在；
		// 走到这里就说明环境出了问题，拒绝并告警比静默敞开安全。
		hlog.CtxErrorf(ctx, "[ADMIN-ENTRY] 取不到入口码（配置行缺失或读库失败），已拒绝本次管理端访问")
		return false
	}
	got = strings.ToLower(strings.TrimSpace(got))
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
