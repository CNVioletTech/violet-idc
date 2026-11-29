package oauth

import (
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/httpx"
	"fmt"
	"net/http"
	"net/url"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Init 初始化 OAuth 提供商
// 根据配置注册启用的 OAuth 提供商到管理器中
func Init(cfg *config.OAuthConfig) error {
	// 配置 HTTP 代理
	if cfg.ProxyURL != "" {
		proxyURL, err := url.Parse(cfg.ProxyURL)
		if err != nil {
			return fmt.Errorf("failed to parse oauth proxy URL: %w", err)
		}
		// 超时和 CheckRedirect 都要跟着一起带上：这里是**整体替换** httpClient，
		// 漏了 Timeout 就把 oauth.go 里设的 15s 覆盖成"永不超时"，
		// 漏了 CheckRedirect 就把"不跟随重定向"这道闸一并覆盖掉
		// （于是 client_secret / access_token 又能被 302 带走）。
		httpClient = &http.Client{
			Timeout:       oauthHTTPTimeout,
			CheckRedirect: httpx.NoRedirect,
			Transport: &http.Transport{
				Proxy: http.ProxyURL(proxyURL),
			},
		}
		hlog.Infof("OAuth HTTP proxy configured: %s", cfg.ProxyURL)
	}

	manager := GetManager()

	if cfg.GitHub.Enabled {
		if cfg.GitHub.ClientID == "" || cfg.GitHub.ClientSecret == "" {
			hlog.Warn("GitHub OAuth is enabled but ClientID or ClientSecret is empty, skipping...")
		} else {
			manager.Register(NewGitHubProvider(cfg.GitHub.ClientID, cfg.GitHub.ClientSecret))
			hlog.Info("GitHub OAuth provider registered")
		}
	}

	if cfg.Discord.Enabled {
		if cfg.Discord.ClientID == "" || cfg.Discord.ClientSecret == "" {
			hlog.Warn("Discord OAuth is enabled but ClientID or ClientSecret is empty, skipping...")
		} else {
			manager.Register(NewDiscordProvider(cfg.Discord.ClientID, cfg.Discord.ClientSecret))
			hlog.Info("Discord OAuth provider registered")
		}
	}

	if cfg.QQ.Enabled {
		if cfg.QQ.ClientID == "" || cfg.QQ.ClientSecret == "" {
			hlog.Warn("QQ OAuth is enabled but ClientID or ClientSecret is empty, skipping...")
		} else {
			manager.Register(NewQQProvider(cfg.QQ.ClientID, cfg.QQ.ClientSecret))
			hlog.Info("QQ OAuth provider registered")
		}
	}

	if cfg.Bilibili.Enabled {
		if cfg.Bilibili.ClientID == "" || cfg.Bilibili.ClientSecret == "" {
			hlog.Warn("Bilibili OAuth is enabled but ClientID or ClientSecret is empty, skipping...")
		} else {
			manager.Register(NewBilibiliProvider(cfg.Bilibili.ClientID, cfg.Bilibili.ClientSecret))
			hlog.Info("Bilibili OAuth provider registered")
		}
	}

	providers := manager.ListProviders()
	hlog.Infof("OAuth initialized with %d provider(s): %v", len(providers), providers)

	return nil
}
