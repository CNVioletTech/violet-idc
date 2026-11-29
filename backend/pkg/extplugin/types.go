package extplugin

import (
	"context"
	"sync"

	"Printf/backend_template/pkg/plugin"
)

// Caller 适配器调用远端动词：自动带上后台为该插件填的配置（config）与契约信封（ctx），
// 回包 data 解进 out（out 可为 nil）。
type Caller func(ctx context.Context, path string, args any, out any) error

// TypeFactory 为一种「本包不认识」的插件类型构造适配器（如注册商 plugins/registrar）。
//
// 这样新插件类型不用改本包：业务包在 init() 里 RegisterType，登记、刷新清单、
// 启动装载都照常走 extplugin_service。返回的插件必须实现 plugin.External
// （ExternalPlugin() 返回 true），否则注册表不允许它被替换/注销。
type TypeFactory func(mf *Manifest, call Caller) (plugin.Plugin, error)

var (
	factoryMu sync.RWMutex
	factories = map[plugin.Type]TypeFactory{}
)

// RegisterType 登记一种外部插件类型的适配器工厂。重复登记以后者为准。
func RegisterType(t plugin.Type, f TypeFactory) {
	if t == "" || f == nil {
		return
	}
	factoryMu.Lock()
	factories[t] = f
	factoryMu.Unlock()
}

func factoryFor(t plugin.Type) (TypeFactory, bool) {
	factoryMu.RLock()
	defer factoryMu.RUnlock()
	f, ok := factories[t]
	return f, ok
}

// typeSupported 内置支持的类型，或有业务包登记了工厂的类型。
func typeSupported(t plugin.Type) bool {
	if supportedTypes[t] {
		return true
	}
	_, ok := factoryFor(t)
	return ok
}
