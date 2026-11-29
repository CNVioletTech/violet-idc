package password

import "sync"

// LegacyVerifier 旧系统密码校验钩子：extra 是 users.extra（含 legacy_password 子对象），
// plain 是本次提交的明文。返回 true 表示旧哈希匹配，调用方应立刻换成 bcrypt 并清掉旧哈希。
//
// 这是迁移模块（biz/service/migration_service）唯一碰到登录链路的地方：
// 未注册时 CheckLegacy 恒为 false，登录行为与从前完全一致。
type LegacyVerifier func(extra map[string]any, plain string) bool

var (
	legacyMu       sync.RWMutex
	legacyVerifier LegacyVerifier
)

// SetLegacyVerifier 注册（迁移模块 init 时调用）；传 nil 关闭。
func SetLegacyVerifier(v LegacyVerifier) {
	legacyMu.Lock()
	defer legacyMu.Unlock()
	legacyVerifier = v
}

// HasLegacyPassword users.extra 里是否带旧哈希。
func HasLegacyPassword(extra map[string]any) bool {
	if extra == nil {
		return false
	}
	lp, ok := extra["legacy_password"].(map[string]any)
	return ok && lp["hash"] != nil && lp["hash"] != ""
}

// CheckLegacy 用注册的钩子校验旧哈希；没有钩子或没有旧哈希 → false。
func CheckLegacy(extra map[string]any, plain string) bool {
	if !HasLegacyPassword(extra) || plain == "" {
		return false
	}
	legacyMu.RLock()
	v := legacyVerifier
	legacyMu.RUnlock()
	if v == nil {
		return false
	}
	return v(extra, plain)
}
