package domain_service

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// Registrar 一个已注册的注册商插件。
type Registrar struct {
	Name     string                 `json:"name"`
	Title    string                 `json:"title"`
	Version  string                 `json:"version"`
	Enabled  bool                   `json:"enabled"`
	External bool                   `json:"external"`
	Info     plugin.RegistrarInfo   `json:"info"`
	P        plugin.RegistrarPlugin `json:"-"`
}

// registrarOverride 测试用：直接注入插件实例（绕开注册表与启用状态）。
var registrarOverride map[string]plugin.RegistrarPlugin

// allRegistrars 注册表里全部注册商插件（含未启用）。
func allRegistrars(ctx context.Context) []Registrar {
	var out []Registrar
	if registrarOverride != nil {
		for name, p := range registrarOverride {
			mf := p.Manifest()
			// 测试注入的实例不看库里的开关，授权闸门和线上一样过（见 registrarFor）
			out = append(out, Registrar{Name: name, Title: mf.Title, Version: mf.Version, Enabled: plugin.Licensed(mf), Info: p.RegistrarInfo(ctx), P: p})
		}
		return out
	}
	for _, p := range plugin.ByType(plugin.TypeRegistrar) {
		rp, ok := p.(plugin.RegistrarPlugin)
		if !ok {
			continue
		}
		mf := p.Manifest()
		out = append(out, Registrar{
			Name: mf.Name, Title: mf.Title, Version: mf.Version,
			Enabled:  globals.PluginManager != nil && globals.PluginManager.IsEnabled(mf.Name),
			External: plugin.IsExternal(mf.Name),
			Info:     rp.RegistrarInfo(ctx),
			P:        rp,
		})
	}
	return out
}

// enabledRegistrars 已启用的注册商插件。生产环境里测试用插件（TestOnly）不算——
// 除非它自己声明允许（mock 的 allow_production）：那种情况插件方法本身会放行。
func enabledRegistrars(ctx context.Context) []Registrar {
	var out []Registrar
	for _, r := range allRegistrars(ctx) {
		if !r.Enabled {
			continue
		}
		out = append(out, r)
	}
	return out
}

// registrar 按名取一个现在能接新单的注册商（新注册、转入、查询、上架、同步价格用）：
// 库里开着，收费插件还要授权有效。
func registrar(ctx context.Context, name string) (*Registrar, bool) {
	return registrarFor(ctx, name, false)
}

// registrarForExisting 已有域名的操作用（续费、赎回、改 DNS / 解析、过户、转出码、同步状态、跑这些任务）：
// 只看库里的开关，不看授权。收费的注册商（西部数码）授权不可用时只挡新注册、转入，已有域名照常——
// 钱收了、域名在客户手里，授权停了也不能让它在注册局那边到期（复查 smart-2，和开通类插件的 Q71 一个道理）。
func registrarForExisting(ctx context.Context, name string) (*Registrar, bool) {
	return registrarFor(ctx, name, true)
}

func registrarFor(ctx context.Context, name string, existing bool) (*Registrar, bool) {
	if registrarOverride != nil {
		if p, ok := registrarOverride[name]; ok {
			mf := p.Manifest()
			// 测试注入的实例不看库里的开关，授权闸门和线上一样过（清单标了收费的要授权）
			if !existing && !plugin.Licensed(mf) {
				return nil, false
			}
			return &Registrar{Name: name, Title: mf.Title, Version: mf.Version, Enabled: true, Info: p.RegistrarInfo(ctx), P: p}, true
		}
		return nil, false
	}
	p, ok := plugin.Get(name)
	if !ok || p.Manifest().Type != plugin.TypeRegistrar {
		return nil, false
	}
	if globals.PluginManager == nil {
		return nil, false
	}
	if on := globals.PluginManager.IsEnabled(name) || (existing && globals.PluginManager.SwitchedOn(name)); !on {
		return nil, false
	}
	rp, ok := p.(plugin.RegistrarPlugin)
	if !ok {
		return nil, false
	}
	mf := p.Manifest()
	return &Registrar{Name: name, Title: mf.Title, Version: mf.Version, Enabled: true,
		External: plugin.IsExternal(name), Info: rp.RegistrarInfo(ctx), P: rp}, true
}

// anySuspendedRegistrar 有没有开着、但因为授权不可用暂停了新单的注册商（已有域名照常管理，主人 Q84）。
func anySuspendedRegistrar() bool {
	if registrarOverride != nil {
		for _, p := range registrarOverride {
			if !plugin.Licensed(p.Manifest()) {
				return true
			}
		}
		return false
	}
	if globals.PluginManager == nil {
		return false
	}
	for _, p := range plugin.ByType(plugin.TypeRegistrar) {
		if _, ok := p.(plugin.RegistrarPlugin); ok && globals.PluginManager.IsSuspended(p.Manifest().Name) {
			return true
		}
	}
	return false
}

// registrarOffReason 注册商现在接不了新单的原因（任务「稍后重试」时写给人看）。
func registrarOffReason(name string) string {
	var p plugin.Plugin
	if q, ok := registrarOverride[name]; ok {
		p = q
	} else if q, ok := plugin.Get(name); ok {
		p = q
	}
	if p != nil && !plugin.Licensed(p.Manifest()) &&
		(registrarOverride != nil || (globals.PluginManager != nil && globals.PluginManager.SwitchedOn(name))) {
		return plugin.SuspendedShort(p.Manifest())
	}
	return globals.PluginManager.OffReason(name)
}

// registrarTitle 展示名（插件不在了也给个名字）。
func registrarTitle(name string) string {
	if registrarOverride != nil {
		if p, ok := registrarOverride[name]; ok {
			return p.Manifest().Title
		}
	}
	if p, ok := plugin.Get(name); ok {
		return p.Manifest().Title
	}
	return name
}

// Features 前端用的能力开关（某个域名所在注册商支持哪些功能）。
type Features struct {
	Transfer      bool `json:"transfer"`
	Redeem        bool `json:"redeem"`
	ChangeContact bool `json:"change_contact"`
	TransferOut   bool `json:"transfer_out"`
	DNS           bool `json:"dns"`
}

func featuresOf(ctx context.Context, r *Registrar) Features {
	if r == nil || r.P == nil {
		return Features{}
	}
	return Features{
		Transfer:      plugin.RegistrarSupports(ctx, r.P, "transfer"),
		Redeem:        plugin.RegistrarSupports(ctx, r.P, "redeem"),
		ChangeContact: plugin.RegistrarSupports(ctx, r.P, "change_contact"),
		TransferOut:   plugin.RegistrarSupports(ctx, r.P, "transfer_out"),
		DNS:           plugin.RegistrarSupports(ctx, r.P, "dns"),
	}
}
