package oauth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"Printf/backend_template/pkg/httpx"
)

var (
	ErrProviderNotFound    = errors.New("oauth provider not found")
	ErrInvalidCode         = errors.New("invalid authorization code")
	ErrGetUserInfoFailed   = errors.New("failed to get user info from provider")
	ErrProviderUnavailable = errors.New("oauth provider is unavailable")
)

// httpClient 是 OAuth 包共享的 HTTP 客户端，支持代理配置
//
// 必须设超时：http.DefaultClient 的 Timeout 是 0（永不超时）。
// OAuth 请求打的是第三方（微信/GitHub/Google）——对端挂起时这个 goroutine
// 就永远挂着，连着它持有的连接和请求上下文一起漏掉，登录高峰时几分钟就能把
// 连接数和 goroutine 堆到不可收拾。15s 远高于任何正常的令牌交换往返。
// CheckRedirect 同样必须设：OAuth 的令牌交换请求体里带着 client_secret、
// 用户信息请求头里带着 access_token。Go 默认最多跟 10 跳重定向，跨 host 时
// 只会剥掉 Authorization，自定义头和请求体照带 —— 一个被攻陷（或仅仅是配错）
// 的授权端点回一个 302，就能把本站的 client_secret / 用户令牌送到任意地址。
// 不跟随，3xx 原样交给调用方按"提供商异常"处理。
var httpClient = &http.Client{
	Timeout:       oauthHTTPTimeout,
	CheckRedirect: httpx.NoRedirect,
}

// oauthHTTPTimeout 单次 OAuth HTTP 请求的整体超时（含连接、TLS、读响应）。
const oauthHTTPTimeout = 15 * time.Second

// OAuthUserInfo OAuth 用户信息
type OAuthUserInfo struct {
	ProviderUID string // 第三方平台唯一标识
	Username    string // 用户名
	Nickname    string // 昵称
	Email       string // 邮箱
	Avatar      string // 头像URL
}

// Provider OAuth 提供商接口
// 实现此接口以添加新的 OAuth 提供商（如 GitHub、Google、QQ、WeChat 等）
type Provider interface {
	// GetName 返回提供商名称
	GetName() string

	// GetAuthURL 获取授权URL
	// state 用于防止CSRF攻击
	// redirectURI 是授权后的回调地址
	GetAuthURL(state string, redirectURI string) string

	// GetUserInfo 通过授权码获取用户信息
	// code 是 OAuth 授权码
	// redirectURI 是回调地址（某些提供商需要验证）
	GetUserInfo(ctx context.Context, code string, redirectURI string) (*OAuthUserInfo, error)
}
