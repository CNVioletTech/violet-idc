package plugin

import (
	"context"
	"sync"
)

// EnableGuard 启用插件前的业务闸门：返回非 nil 表示现在不能启用。
//
// 用途举例：外部注册商插件会经手客户的实名证件，管理员启用前必须先确认
// 「证件会发到该插件服务器」（domain_service 登记的闸门）。插件管理接口在
// 真正写库之前逐个调用已登记的闸门，任何一个拒绝就不启用。
type EnableGuard func(ctx context.Context, p Plugin) error

// GuardError 闸门拒绝时带业务错误码，插件管理接口按它回给前端。
type GuardError struct {
	Code    int
	Message string
	Data    any
}

func (e *GuardError) Error() string { return e.Message }

var (
	guardMu sync.RWMutex
	guards  []EnableGuard
)

// RegisterEnableGuard 登记一个启用闸门（业务包 init() 里调用）。
func RegisterEnableGuard(g EnableGuard) {
	if g == nil {
		return
	}
	guardMu.Lock()
	guards = append(guards, g)
	guardMu.Unlock()
}

// CheckEnable 依次跑全部闸门，第一个拒绝的错误原样返回。
func CheckEnable(ctx context.Context, p Plugin) error {
	guardMu.RLock()
	gs := append([]EnableGuard(nil), guards...)
	guardMu.RUnlock()
	for _, g := range gs {
		if err := g(ctx, p); err != nil {
			return err
		}
	}
	return nil
}
