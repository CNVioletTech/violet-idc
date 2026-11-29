package auth_service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"time"

	json "github.com/goccy/go-json"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

var (
	ErrOAuthProviderDisabled = code.OAuthProviderDisabled
	ErrOAuthInvalidState     = code.OAuthInvalidState
	ErrOAuthMissingRedirect  = code.OAuthMissingRedirect
)

// OAuthState OAuth state 参数结构
type OAuthState struct {
	RedirectURI string `json:"r"` // 前端重定向地址
	Nonce       string `json:"n"` // 随机字符串防止 CSRF
	Exp         int64  `json:"e"` // Unix 秒；签名不带过期的话一段 state 永久有效，可被无限重放
}

// oauthStateTTL state 有效期。第三方授权页从跳出到回来一般在几分钟内。
const oauthStateTTL = 10 * time.Minute

// GetOAuthURL 获取 OAuth 授权 URL 并重定向
// 返回值: authURL (授权 URL), error
func (s *AuthService) GetOAuthURL(ctx context.Context, c *app.RequestContext, req *auth.GetOAuthURLReq) (string, int) {
	hlog.Infof("[OAuth] GetOAuthURL: provider=%s", req.Provider)

	if s.oauthManager == nil || !s.oauthManager.HasProvider(req.Provider) {
		hlog.Warnf("[OAuth] GetOAuthURL: provider not found: %s", req.Provider)
		return "", code.OAuthProviderNotFound
	}

	providerConfig := s.providerConfig(req.Provider)
	if providerConfig == nil || !providerConfig.Enabled {
		hlog.Warnf("[OAuth] GetOAuthURL: provider disabled: %s", req.Provider)
		return "", code.OAuthProviderDisabled
	}

	redirectURI := ""
	if req.RedirectUri != nil && *req.RedirectUri != "" {
		redirectURI = *req.RedirectUri
	} else if providerConfig.DefaultRedirect != "" {
		redirectURI = providerConfig.DefaultRedirect
	} else {
		hlog.Warnf("[OAuth] GetOAuthURL: no redirect_uri available for provider=%s", req.Provider)
		return "", code.OAuthMissingRedirect
	}

	hlog.Debugf("[OAuth] GetOAuthURL: resolved redirect_uri=%s for provider=%s", redirectURI, req.Provider)

	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		hlog.Errorf("[OAuth] GetOAuthURL: failed to generate nonce: %v", err)
		return "", code.OAuthGenerateNonceFailed
	}
	nonce := base64.URLEncoding.EncodeToString(nonceBytes)
	// 同一个 nonce 同时下发到发起方浏览器的 Cookie，回调时二者必须一致（见 OAuthCallback）。
	middleware.SetOAuthNonceCookie(c, nonce)

	stateData := OAuthState{
		RedirectURI: redirectURI,
		Nonce:       nonce,
		Exp:         time.Now().Add(oauthStateTTL).Unix(),
	}

	stateJSON, err := json.Marshal(stateData)
	if err != nil {
		hlog.Errorf("[OAuth] GetOAuthURL: failed to marshal state: %v", err)
		return "", code.OAuthMarshalStateFailed
	}

	payload := base64.URLEncoding.EncodeToString(stateJSON)
	state := s.signState(payload)

	callbackURL := providerConfig.CallbackURL
	hlog.Debugf("[OAuth] GetOAuthURL: callback_url=%s for provider=%s", callbackURL, req.Provider)

	authURL, err := s.oauthManager.GetAuthURL(req.Provider, state, callbackURL)
	if err != nil {
		hlog.Errorf("[OAuth] GetOAuthURL: failed to get auth URL: provider=%s, err=%v", req.Provider, err)
		return "", code.OAuthGetAuthURLFailed
	}

	hlog.Infof("[OAuth] GetOAuthURL: generated auth URL for provider=%s", req.Provider)
	return authURL, code.Success
}
