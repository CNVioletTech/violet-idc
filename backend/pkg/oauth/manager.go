package oauth

import (
	"context"
	"sync"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Manager OAuth 提供商管理器
type Manager struct {
	providers map[string]Provider
	mu        sync.RWMutex
}

var (
	manager *Manager
	once    sync.Once
)

// GetManager 获取 OAuth 管理器单例
func GetManager() *Manager {
	once.Do(func() {
		manager = &Manager{
			providers: make(map[string]Provider),
		}
	})
	return manager
}

// Register 注册 OAuth 提供商
func (m *Manager) Register(provider Provider) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.providers[provider.GetName()] = provider
}

// Unregister 注销 OAuth 提供商
func (m *Manager) Unregister(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.providers, name)
}

// GetProvider 获取指定的 OAuth 提供商
func (m *Manager) GetProvider(name string) (Provider, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	provider, ok := m.providers[name]
	if !ok {
		return nil, ErrProviderNotFound
	}
	return provider, nil
}

// HasProvider 检查是否存在指定的提供商
func (m *Manager) HasProvider(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.providers[name]
	return ok
}

// ListProviders 列出所有已注册的提供商名称
func (m *Manager) ListProviders() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.providers))
	for name := range m.providers {
		names = append(names, name)
	}
	return names
}

// GetAuthURL 获取指定提供商的授权URL
func (m *Manager) GetAuthURL(providerName, state, redirectURI string) (string, error) {
	hlog.Debugf("[OAuth] Manager.GetAuthURL: provider=%s, redirect_uri=%s", providerName, redirectURI)
	provider, err := m.GetProvider(providerName)
	if err != nil {
		hlog.Warnf("[OAuth] Manager.GetAuthURL: provider not found: %s", providerName)
		return "", err
	}
	authURL := provider.GetAuthURL(state, redirectURI)
	hlog.Debugf("[OAuth] Manager.GetAuthURL: generated URL for provider=%s", providerName)
	return authURL, nil
}

// GetUserInfo 通过授权码从指定提供商获取用户信息
func (m *Manager) GetUserInfo(ctx context.Context, providerName, code, redirectURI string) (*OAuthUserInfo, error) {
	hlog.Infof("[OAuth] Manager.GetUserInfo: provider=%s, code_len=%d, redirect_uri=%s",
		providerName, len(code), redirectURI)
	provider, err := m.GetProvider(providerName)
	if err != nil {
		hlog.Warnf("[OAuth] Manager.GetUserInfo: provider not found: %s", providerName)
		return nil, err
	}
	userInfo, err := provider.GetUserInfo(ctx, code, redirectURI)
	if err != nil {
		hlog.Errorf("[OAuth] Manager.GetUserInfo: failed: provider=%s, err=%v", providerName, err)
		return nil, err
	}
	hlog.Infof("[OAuth] Manager.GetUserInfo: success: provider=%s, provider_uid=%s, username=%s",
		providerName, userInfo.ProviderUID, userInfo.Username)
	return userInfo, nil
}
