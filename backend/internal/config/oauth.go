package config

import "time"

// OAuthConfig OAuth 配置
type OAuthConfig struct {
	ProxyURL string              `env:"PROXY_URL"` // HTTP 代理地址，如 http://127.0.0.1:7890
	GitHub   OAuthProviderConfig `envPrefix:"GITHUB_"`
	Discord  OAuthProviderConfig `envPrefix:"DISCORD_"`
	QQ       OAuthProviderConfig `envPrefix:"QQ_"`
	Bilibili OAuthProviderConfig `envPrefix:"BILIBILI_"`
}

// OAuthProviderConfig 单个 OAuth 提供商配置
type OAuthProviderConfig struct {
	Enabled         bool   `env:"ENABLED" envDefault:"false"`
	ClientID        string `env:"CLIENT_ID"`
	ClientSecret    string `env:"CLIENT_SECRET"`
	CallbackURL     string `env:"CALLBACK_URL"`     // 后端回调地址，如 https://api.example.com/api/v1/auth/oauth/github/callback
	DefaultRedirect string `env:"DEFAULT_REDIRECT"` // 默认前端重定向地址
}

// OAuthServerConfig OAuth2 授权服务端配置
type OAuthServerConfig struct {
	Enabled              bool          `env:"ENABLED" envDefault:"true"`
	AccessTokenTTL       time.Duration `env:"ACCESS_TOKEN_TTL" envDefault:"1h"`
	RefreshTokenTTL      time.Duration `env:"REFRESH_TOKEN_TTL" envDefault:"720h"` // 30 days
	AuthorizationCodeTTL time.Duration `env:"AUTHORIZATION_CODE_TTL" envDefault:"10m"`
}
