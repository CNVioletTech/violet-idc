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

// IsEnabled 是否启用。未在库中记录的插件默认视为未启用（须显式开启）。
func (m *Manager) IsEnabled(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.cache[name]
	return ok && s.Enabled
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

// FirstEnabled 返回某类型下第一个已启用的插件（按 name 序），无则 nil。
// 便于"默认渠道"场景；多渠道并存时业务按 name 精确取。
func (m *Manager) FirstEnabled(t Type) Plugin {
	for _, p := range ByType(t) {
		if m.IsEnabled(p.Manifest().Name) {
			return p
		}
	}
	return nil
}
