package plugin

import (
	"context"
	"sync"
)

// State 一个插件的运行时状态（落库）。
type State struct {
	Name    string            `json:"name"`
	Enabled bool              `json:"enabled"`
	Config  map[string]string `json:"config"`
}

// Store 插件运行时状态的持久化接口（DB 实现放 internal，pkg 不依赖 DB）。
type Store interface {
	// LoadAll 读取全部已保存状态（name → State）。
	LoadAll(ctx context.Context) (map[string]State, error)
	// Save 覆盖保存一个插件的状态（upsert）。
	Save(ctx context.Context, s State) error
}

// Manager 合并"编译期注册表"与"运行时状态"，供业务查询是否启用/取配置。
type Manager struct {
	store Store
	mu    sync.RWMutex
	cache map[string]State
}

// NewManager 创建管理器并首次加载状态。
func NewManager(ctx context.Context, store Store) (*Manager, error) {
	m := &Manager{store: store, cache: map[string]State{}}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

// Reload 从 store 重新加载状态缓存。
func (m *Manager) Reload(ctx context.Context) error {
	states, err := m.store.LoadAll(ctx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.cache = states
	m.mu.Unlock()
	return nil
}

// SwitchedOn 库里的启用开关是不是开着（不看授权）。未在库中记录的插件默认视为没开（须显式开启）。
//
// 只给两类地方用：后台显示 / 操作开关；以及「收尾」的路径（支付回调、主动查单、退款）——
// 那些事不能因为授权没了就不办。其余「用插件干活」的地方一律问 IsEnabled。
func (m *Manager) SwitchedOn(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.cache[name]
	return ok && s.Enabled
}

// IsEnabled 这个插件现在生效吗：库里开着，并且（不是收费插件，或者授权有效且证书里有它）。
//
// 授权一旦不可用，开着的收费插件立刻不再生效；授权恢复后自动恢复（开关和配置都没动过）。见 license_gate.go。
func (m *Manager) IsEnabled(name string) bool {
	return m.SwitchedOn(name) && licensedByName(name)
}

// IsSuspended 库里开着、但因为授权不可用而停用了。
func (m *Manager) IsSuspended(name string) bool {
	return m.SwitchedOn(name) && !licensedByName(name)
}

// HasRecord 这个插件有没有被用过的痕迹：开关开着，或者存过配置。
// 用来分清「买过但现在授权停了」和「从来没买」：前者后台要列出来并标明停用，后者不列。
func (m *Manager) HasRecord(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.cache[name]
	if !ok {
		return false
	}
	if s.Enabled {
		return true
	}
	for _, v := range s.Config {
		if v != "" {
			return true
		}
	}
	return false
}

// OffReason 这个插件现在不生效的原因，给提示用：「授权不可用，已停用」或「未启用」。
// 只挡新单的类型（开通类 Q71、注册商、邮箱服务商）说法不同，见 SuspendedShort。
func (m *Manager) OffReason(name string) string {
	if m != nil && m.IsSuspended(name) {
		if p, ok := Get(name); ok {
			return SuspendedShort(p.Manifest())
		}
		return "授权不可用，已停用"
	}
	return "未启用"
}

// SuspendedPlugins 现在因为授权停用的收费插件（库里开着的那些），按名字排序。后台横幅用。
func (m *Manager) SuspendedPlugins() []Suspended {
	out := []Suspended{}
	for _, p := range All() {
		mf := p.Manifest()
		if m.SwitchedOn(mf.Name) && !Licensed(mf) {
			out = append(out, Suspended{Name: mf.Name, Title: mf.Title, Type: mf.Type})
		}
	}
	return out
}

// Config 取插件配置（副本）。
func (m *Manager) Config(name string) map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]string{}
	if s, ok := m.cache[name]; ok {
		for k, v := range s.Config {
			out[k] = v
		}
	}
	return out
}

// SetEnabled 启停一个插件（须为已注册插件）。
func (m *Manager) SetEnabled(ctx context.Context, name string, enabled bool) error {
	return m.mutate(ctx, name, func(s *State) { s.Enabled = enabled })
}

// SetConfig 覆盖保存插件配置。
func (m *Manager) SetConfig(ctx context.Context, name string, cfg map[string]string) error {
	return m.mutate(ctx, name, func(s *State) { s.Config = cfg })
}

func (m *Manager) mutate(ctx context.Context, name string, fn func(*State)) error {
	m.mu.Lock()
	s := m.cache[name]
	s.Name = name
	if s.Config == nil {
		s.Config = map[string]string{}
	}
	fn(&s)
	m.cache[name] = s
	m.mu.Unlock()
	return m.store.Save(ctx, s)
}

// FirstEnabled 返回某类型下第一个现在生效的插件（按 name 序；授权停用的收费插件不算），无则 nil。
// 便于"默认渠道"场景；多渠道并存时业务按 name 精确取。
func (m *Manager) FirstEnabled(t Type) Plugin {
	for _, p := range ByType(t) {
		if m.IsEnabled(p.Manifest().Name) {
			return p
		}
	}
	return nil
}
