package mail_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/service/extplugin_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// Provider 一个已注册的邮箱服务商插件。
type Provider struct {
	Name     string                    `json:"name"`
	Title    string                    `json:"title"`
	Version  string                    `json:"version"`
	Enabled  bool                      `json:"enabled"`
	External bool                      `json:"external"`
	Info     plugin.MailProviderInfo   `json:"info"`
	P        plugin.MailProviderPlugin `json:"-"`
}

// providerOverride 测试用：直接注入插件实例（绕开注册表与启用状态）。
var providerOverride map[string]plugin.MailProviderPlugin

func newProvider(ctx context.Context, name string, p plugin.MailProviderPlugin, enabled bool) Provider {
	mf := p.Manifest()
	return Provider{Name: name, Title: mf.Title, Version: mf.Version, Enabled: enabled,
		External: plugin.IsExternal(name), Info: p.MailInfo(ctx), P: p}
}

// allProviders 注册表里全部邮箱服务商插件（含未启用）。
func allProviders(ctx context.Context) []Provider {
	var out []Provider
	if providerOverride != nil {
		for name, p := range providerOverride {
			// 测试注入的实例不看库里的开关，授权闸门和线上一样过（见 providerFor）
			out = append(out, newProvider(ctx, name, p, plugin.Licensed(p.Manifest())))
		}
		return out
	}
	for _, p := range plugin.ByType(plugin.TypeMailProvider) {
		mp, ok := p.(plugin.MailProviderPlugin)
		if !ok {
			continue
		}
		name := p.Manifest().Name
		out = append(out, newProvider(ctx, name, mp, globals.PluginManager != nil && globals.PluginManager.IsEnabled(name)))
	}
	return out
}

// provider 按名取一个现在能接新单的邮箱服务商（新开通、上架、同步价格用）：库里开着，收费插件还要授权有效。
func provider(ctx context.Context, name string) (*Provider, bool) {
	return providerFor(ctx, name, false)
}

// providerForExisting 已开通邮箱的操作用（续费、加用户、升级、换绑、管理、同步、跑这些任务）：只看库里的开关，
// 不看授权。收费的服务商（西部数码企业邮局）授权不可用时只挡新开通，已开通的邮箱照常——
// 钱收了、客户在用，授权停了也不能让它到期（复查 smart-2，和开通类插件的 Q71 一个道理）。
func providerForExisting(ctx context.Context, name string) (*Provider, bool) {
	return providerFor(ctx, name, true)
}

func providerFor(ctx context.Context, name string, existing bool) (*Provider, bool) {
	if providerOverride != nil {
		if p, ok := providerOverride[name]; ok {
			// 测试注入的实例不看库里的开关，授权闸门和线上一样过（清单标了收费的要授权）
			if !existing && !plugin.Licensed(p.Manifest()) {
				return nil, false
			}
			v := newProvider(ctx, name, p, true)
			return &v, true
		}
		return nil, false
	}
	p, ok := plugin.Get(name)
	if !ok || p.Manifest().Type != plugin.TypeMailProvider {
		return nil, false
	}
	if globals.PluginManager == nil {
		return nil, false
	}
	if on := globals.PluginManager.IsEnabled(name) || (existing && globals.PluginManager.SwitchedOn(name)); !on {
		return nil, false
	}
	mp, ok := p.(plugin.MailProviderPlugin)
	if !ok {
		return nil, false
	}
	v := newProvider(ctx, name, mp, true)
	return &v, true
}

// usableProviders 能卖货的服务商：已启用；生产环境里测试插件不算（除非它自己的配置放开了）。
func usableProviders(ctx context.Context) []Provider {
	var out []Provider
	for _, p := range allProviders(ctx) {
		if !p.Enabled {
			continue
		}
		if p.Info.TestOnly && isProduction() && !testAllowedInProd(p.Name) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func testAllowedInProd(name string) bool {
	if globals.PluginManager == nil {
		return false
	}
	v := strings.ToLower(strings.TrimSpace(globals.PluginManager.Config(name)["allow_production"]))
	return v == "1" || v == "true" || v == "on"
}

// anySuspendedProvider 有没有开着、但因为授权不可用暂停了新开通的邮箱服务商（已开通的邮箱照常管理，主人 Q84）。
func anySuspendedProvider() bool {
	if providerOverride != nil {
		for _, p := range providerOverride {
			if !plugin.Licensed(p.Manifest()) {
				return true
			}
		}
		return false
	}
	if globals.PluginManager == nil {
		return false
	}
	for _, p := range plugin.ByType(plugin.TypeMailProvider) {
		if _, ok := p.(plugin.MailProviderPlugin); ok && globals.PluginManager.IsSuspended(p.Manifest().Name) {
			return true
		}
	}
	return false
}

// providerOffReason 服务商现在接不了新单的原因（任务「稍后重试」时写给人看）。
func providerOffReason(name string) string {
	var p plugin.Plugin
	if q, ok := providerOverride[name]; ok {
		p = q
	} else if q, ok := plugin.Get(name); ok {
		p = q
	}
	if p != nil && !plugin.Licensed(p.Manifest()) &&
		(providerOverride != nil || (globals.PluginManager != nil && globals.PluginManager.SwitchedOn(name))) {
		return plugin.SuspendedShort(p.Manifest())
	}
	return globals.PluginManager.OffReason(name)
}

// providerTitle 展示名（插件不在了也给个名字）。
func providerTitle(name string) string {
	if providerOverride != nil {
		if p, ok := providerOverride[name]; ok {
			return p.Manifest().Title
		}
	}
	if p, ok := plugin.Get(name); ok {
		return p.Manifest().Title
	}
	return name
}

// Features 前端用的能力开关。
type Features struct {
	UpgradeEdition bool `json:"upgrade_edition"` // 能升级版本
	ChangeDomain   bool `json:"change_domain"`   // 已开通的邮箱能换绑域名
}

func featuresOf(ctx context.Context, p *Provider) Features {
	if p == nil || p.P == nil {
		return Features{}
	}
	return Features{
		UpgradeEdition: plugin.MailSupports(ctx, p.P, "upgrade_edition"),
		ChangeDomain:   plugin.MailSupports(ctx, p.P, "change_domain"),
	}
}

// ProviderView 管理端服务商列表（启用 / 配置走现有「插件管理」，这里只给邮箱业务关心的信息）。
type ProviderView struct {
	Name         string               `json:"name"`
	Title        string               `json:"title"`
	Version      string               `json:"version"`
	Enabled      bool                 `json:"enabled"`
	External     bool                 `json:"external"`
	Offline      bool                 `json:"offline"` // 外部插件最近一次探活失败
	TestOnly     bool                 `json:"test_only"`
	Features     Features             `json:"features"`
	Editions     []plugin.MailEdition `json:"editions"` // 插件声明的版本
	MinUsers     int                  `json:"min_users"`
	MaxUsers     int                  `json:"max_users"`
	MinYears     int                  `json:"min_years"`
	MaxYears     int                  `json:"max_years"`
	PasswordRule string               `json:"password_rule"`
	EditionCount int                  `json:"edition_count"` // 后台已有的版本行（含停售）
	Description  string               `json:"description"`
}

// AdminListProviders 全部邮箱服务商插件。
func AdminListProviders(ctx context.Context) []ProviderView {
	counts := map[string]int{}
	for _, e := range loadEditions(ctx) {
		counts[e.Provider]++
	}
	out := []ProviderView{}
	for _, p := range allProviders(ctx) {
		p := p
		minY, maxY := p.Info.Years()
		v := ProviderView{Name: p.Name, Title: p.Title, Version: p.Version, Enabled: p.Enabled, External: p.External,
			TestOnly: p.Info.TestOnly, Features: featuresOf(ctx, &p), Editions: p.Info.Editions,
			MinUsers: p.Info.MinUsers, MaxUsers: p.Info.MaxUsers, MinYears: minY, MaxYears: maxY,
			PasswordRule: p.Info.PasswordRule, EditionCount: counts[p.Name], Description: p.P.Manifest().Description}
		if v.Editions == nil {
			v.Editions = []plugin.MailEdition{}
		}
		if p.External {
			v.Offline = extplugin_service.IsOffline(p.Name)
		}
		out = append(out, v)
	}
	return out
}
