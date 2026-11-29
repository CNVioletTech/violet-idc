package oauth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"Printf/backend_template/pkg/httpx"

	json "github.com/goccy/go-json"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	qqAuthURL     = "https://graph.qq.com/oauth2.0/authorize"
	qqTokenURL    = "https://graph.qq.com/oauth2.0/token"
	qqOpenIDURL   = "https://graph.qq.com/oauth2.0/me"
	qqUserInfoURL = "https://graph.qq.com/user/get_user_info"
	qqName        = "qq"
)

// QQProvider QQ OAuth 提供商
type QQProvider struct {
	clientID     string // QQ 互联的 APP ID
	clientSecret string // QQ 互联的 APP Key
}

// NewQQProvider 创建 QQ OAuth 提供商实例
func NewQQProvider(clientID, clientSecret string) *QQProvider {
	return &QQProvider{
		clientID:     clientID,
		clientSecret: clientSecret,
	}
}

// GetName 返回提供商名称
func (p *QQProvider) GetName() string {
	return qqName
}

// GetAuthURL 获取 QQ 授权 URL
func (p *QQProvider) GetAuthURL(state string, redirectURI string) string {
	params := url.Values{}
	params.Set("client_id", p.clientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("response_type", "code")
	params.Set("scope", "get_user_info")
	params.Set("state", state)

	return fmt.Sprintf("%s?%s", qqAuthURL, params.Encode())
}

// GetUserInfo 通过授权码获取 QQ 用户信息
func (p *QQProvider) GetUserInfo(ctx context.Context, code string, redirectURI string) (*OAuthUserInfo, error) {
	hlog.Infof("[OAuth:QQ] GetUserInfo: exchanging code for token, code_len=%d, redirect_uri=%s", len(code), redirectURI)

	accessToken, err := p.getAccessToken(ctx, code, redirectURI)
	if err != nil {
		hlog.Errorf("[OAuth:QQ] GetUserInfo: token exchange failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:QQ] GetUserInfo: token exchange success, fetching openid")

	openID, err := p.getOpenID(ctx, accessToken)
	if err != nil {
		hlog.Errorf("[OAuth:QQ] GetUserInfo: openid fetch failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:QQ] GetUserInfo: openid obtained, fetching user info")

	userInfo, err := p.getUserInfo(ctx, accessToken, openID)
	if err != nil {
		hlog.Errorf("[OAuth:QQ] GetUserInfo: user info fetch failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:QQ] GetUserInfo: success, openid=%s, nickname=%s", openID, userInfo.Nickname)
	return userInfo, nil
}

// getAccessToken 通过授权码获取 access_token
func (p *QQProvider) getAccessToken(ctx context.Context, code string, redirectURI string) (string, error) {
	hlog.Debugf("[OAuth:QQ] getAccessToken: requesting token from %s", qqTokenURL)

	params := url.Values{}
	params.Set("grant_type", "authorization_code")
	params.Set("client_id", p.clientID)
	params.Set("client_secret", p.clientSecret)
	params.Set("code", code)
	params.Set("redirect_uri", redirectURI)
	params.Set("fmt", "json")

	reqURL := fmt.Sprintf("%s?%s", qqTokenURL, params.Encode())
	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to request token: %w", err)
	}
	defer resp.Body.Close()

	hlog.Debugf("[OAuth:QQ] getAccessToken: response status=%d", resp.StatusCode)

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		ExpiresIn    string `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		Error        int    `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}

	if err := json.Unmarshal(body, &tokenResp); err != nil {
		hlog.Errorf("[OAuth:QQ] getAccessToken: failed to parse response: %v, body=%s", err, redactBody(body))
		return "", fmt.Errorf("failed to parse token response: %w", err)
	}

	if tokenResp.Error != 0 {
		hlog.Errorf("[OAuth:QQ] getAccessToken: provider error: code=%d, desc=%s", tokenResp.Error, tokenResp.ErrorDesc)
		return "", fmt.Errorf("qq oauth error %d: %s", tokenResp.Error, tokenResp.ErrorDesc)
	}

	if tokenResp.AccessToken == "" {
		hlog.Warnf("[OAuth:QQ] getAccessToken: empty access_token in response")
		return "", ErrInvalidCode
	}

	hlog.Debugf("[OAuth:QQ] getAccessToken: token obtained")
	return tokenResp.AccessToken, nil
}

// getOpenID 通过 access_token 获取 openid
func (p *QQProvider) getOpenID(ctx context.Context, accessToken string) (string, error) {
	hlog.Debugf("[OAuth:QQ] getOpenID: requesting openid from %s", qqOpenIDURL)

	params := url.Values{}
	params.Set("access_token", accessToken)
	params.Set("fmt", "json")

	reqURL := fmt.Sprintf("%s?%s", qqOpenIDURL, params.Encode())
	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to request openid: %w", err)
	}
	defer resp.Body.Close()

	hlog.Debugf("[OAuth:QQ] getOpenID: response status=%d", resp.StatusCode)

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	bodyStr := strings.TrimSpace(string(body))

	if strings.HasPrefix(bodyStr, "callback") {
		hlog.Debugf("[OAuth:QQ] getOpenID: detected callback format, extracting JSON")
		re := regexp.MustCompile(`callback\s*\(\s*(\{.*\})\s*\)\s*;?`)
		matches := re.FindStringSubmatch(bodyStr)
		if len(matches) >= 2 {
			bodyStr = matches[1]
		}
	}

	var openIDResp struct {
		ClientID  string `json:"client_id"`
		OpenID    string `json:"openid"`
		Error     int    `json:"error"`
		ErrorDesc string `json:"error_description"`
	}

	if err := json.Unmarshal([]byte(bodyStr), &openIDResp); err != nil {
		hlog.Errorf("[OAuth:QQ] getOpenID: failed to parse response: %v, body=%s", err, redactBody([]byte(bodyStr)))
		return "", fmt.Errorf("failed to parse openid response: %w", err)
	}

	if openIDResp.Error != 0 {
		hlog.Errorf("[OAuth:QQ] getOpenID: provider error: code=%d, desc=%s", openIDResp.Error, openIDResp.ErrorDesc)
		return "", fmt.Errorf("qq oauth error %d: %s", openIDResp.Error, openIDResp.ErrorDesc)
	}

	if openIDResp.OpenID == "" {
		hlog.Warnf("[OAuth:QQ] getOpenID: empty openid in response")
		return "", ErrGetUserInfoFailed
	}

	hlog.Debugf("[OAuth:QQ] getOpenID: obtained openid=%s", openIDResp.OpenID)
	return openIDResp.OpenID, nil
}

// getUserInfo 通过 access_token 和 openid 获取用户信息
func (p *QQProvider) getUserInfo(ctx context.Context, accessToken, openID string) (*OAuthUserInfo, error) {
	hlog.Debugf("[OAuth:QQ] getUserInfo: requesting user info from %s, openid=%s", qqUserInfoURL, openID)

	params := url.Values{}
	params.Set("access_token", accessToken)
	params.Set("oauth_consumer_key", p.clientID)
	params.Set("openid", openID)

	reqURL := fmt.Sprintf("%s?%s", qqUserInfoURL, params.Encode())
	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to request user info: %w", err)
	}
	defer resp.Body.Close()

	hlog.Debugf("[OAuth:QQ] getUserInfo: response status=%d", resp.StatusCode)

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var userResp struct {
		Ret           int    `json:"ret"`
		Msg           string `json:"msg"`
		Nickname      string `json:"nickname"`
		FigureURL     string `json:"figureurl"`
		FigureURL1    string `json:"figureurl_1"`
		FigureURL2    string `json:"figureurl_2"`
		FigureURLQQ   string `json:"figureurl_qq"`
		FigureURLQQ1  string `json:"figureurl_qq_1"`
		FigureURLQQ2  string `json:"figureurl_qq_2"`
		Gender        string `json:"gender"`
		GenderType    int    `json:"gender_type"`
		Province      string `json:"province"`
		City          string `json:"city"`
		Year          string `json:"year"`
		Constellation string `json:"constellation"`
	}

	if err := json.Unmarshal(body, &userResp); err != nil {
		hlog.Errorf("[OAuth:QQ] getUserInfo: failed to parse response: %v", err)
		return nil, fmt.Errorf("failed to parse user info: %w", err)
	}

	if userResp.Ret != 0 {
		hlog.Errorf("[OAuth:QQ] getUserInfo: provider error: ret=%d, msg=%s", userResp.Ret, userResp.Msg)
		return nil, fmt.Errorf("qq get user info error %d: %s", userResp.Ret, userResp.Msg)
	}

	hlog.Debugf("[OAuth:QQ] getUserInfo: parsed user: nickname=%s", userResp.Nickname)

	// 选择最大的头像
	avatar := userResp.FigureURLQQ2
	if avatar == "" {
		avatar = userResp.FigureURLQQ1
	}
	if avatar == "" {
		avatar = userResp.FigureURL2
	}
	if avatar == "" {
		avatar = userResp.FigureURL1
	}
	if avatar == "" {
		avatar = userResp.FigureURL
	}

	return &OAuthUserInfo{
		ProviderUID: openID,
		Username:    userResp.Nickname, // QQ 没有 username，使用昵称代替
		Nickname:    userResp.Nickname,
		Email:       "", // QQ 不提供邮箱
		Avatar:      avatar,
	}, nil
}
