package oauth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/httpx"

	json "github.com/goccy/go-json"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	githubAuthURL  = "https://github.com/login/oauth/authorize"
	githubTokenURL = "https://github.com/login/oauth/access_token"
	githubUserURL  = "https://api.github.com/user"
	githubName     = "github"
)

// GitHubProvider GitHub OAuth 提供商
type GitHubProvider struct {
	clientID     string
	clientSecret string
}

// NewGitHubProvider 创建 GitHub OAuth 提供商实例
func NewGitHubProvider(clientID, clientSecret string) *GitHubProvider {
	return &GitHubProvider{
		clientID:     clientID,
		clientSecret: clientSecret,
	}
}

// GetName 返回提供商名称
func (p *GitHubProvider) GetName() string {
	return githubName
}

// GetAuthURL 获取 GitHub 授权 URL
func (p *GitHubProvider) GetAuthURL(state string, redirectURI string) string {
	params := url.Values{}
	params.Set("client_id", p.clientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("scope", "read:user user:email")
	params.Set("state", state)

	return fmt.Sprintf("%s?%s", githubAuthURL, params.Encode())
}

// GetUserInfo 通过授权码获取 GitHub 用户信息
func (p *GitHubProvider) GetUserInfo(ctx context.Context, code string, redirectURI string) (*OAuthUserInfo, error) {
	hlog.Infof("[OAuth:GitHub] GetUserInfo: exchanging code for token, code_len=%d, redirect_uri=%s", len(code), redirectURI)

	accessToken, err := p.getAccessToken(ctx, code, redirectURI)
	if err != nil {
		hlog.Errorf("[OAuth:GitHub] GetUserInfo: token exchange failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:GitHub] GetUserInfo: token exchange success, fetching user info")

	userInfo, err := p.getUserInfo(ctx, accessToken)
	if err != nil {
		hlog.Errorf("[OAuth:GitHub] GetUserInfo: user info fetch failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:GitHub] GetUserInfo: success, uid=%s, username=%s", userInfo.ProviderUID, userInfo.Username)
	return userInfo, nil
}

// getAccessToken 通过授权码获取 access_token
func (p *GitHubProvider) getAccessToken(ctx context.Context, code string, redirectURI string) (string, error) {
	hlog.Debugf("[OAuth:GitHub] getAccessToken: requesting token from %s", githubTokenURL)

	data := url.Values{}
	data.Set("client_id", p.clientID)
	data.Set("client_secret", p.clientSecret)
	data.Set("code", code)
	data.Set("redirect_uri", redirectURI)

	req, err := http.NewRequestWithContext(ctx, "POST", githubTokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to request token: %w", err)
	}
	defer resp.Body.Close()

	hlog.Debugf("[OAuth:GitHub] getAccessToken: response status=%d", resp.StatusCode)

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		Scope       string `json:"scope"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}

	if err := json.Unmarshal(body, &tokenResp); err != nil {
		hlog.Errorf("[OAuth:GitHub] getAccessToken: failed to parse response: %v, body=%s", err, redactBody(body))
		return "", fmt.Errorf("failed to parse token response: %w", err)
	}

	if tokenResp.Error != "" {
		hlog.Errorf("[OAuth:GitHub] getAccessToken: provider error: %s - %s", tokenResp.Error, tokenResp.ErrorDesc)
		return "", fmt.Errorf("%s: %s", tokenResp.Error, tokenResp.ErrorDesc)
	}

	if tokenResp.AccessToken == "" {
		hlog.Warnf("[OAuth:GitHub] getAccessToken: empty access_token in response")
		return "", ErrInvalidCode
	}

	hlog.Debugf("[OAuth:GitHub] getAccessToken: token obtained, scope=%s", tokenResp.Scope)
	return tokenResp.AccessToken, nil
}

// getUserInfo 通过 access_token 获取用户信息
func (p *GitHubProvider) getUserInfo(ctx context.Context, accessToken string) (*OAuthUserInfo, error) {
	hlog.Debugf("[OAuth:GitHub] getUserInfo: requesting user info from %s", githubUserURL)

	req, err := http.NewRequestWithContext(ctx, "GET", githubUserURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to request user info: %w", err)
	}
	defer resp.Body.Close()

	hlog.Debugf("[OAuth:GitHub] getUserInfo: response status=%d", resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		hlog.Errorf("[OAuth:GitHub] getUserInfo: unexpected status code: %d", resp.StatusCode)
		return nil, ErrGetUserInfoFailed
	}

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var userResp struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		AvatarURL string `json:"avatar_url"`
	}

	if err := json.Unmarshal(body, &userResp); err != nil {
		hlog.Errorf("[OAuth:GitHub] getUserInfo: failed to parse response: %v", err)
		return nil, fmt.Errorf("failed to parse user info: %w", err)
	}

	nickname := userResp.Name
	if nickname == "" {
		nickname = userResp.Login
	}

	hlog.Debugf("[OAuth:GitHub] getUserInfo: parsed user: id=%d, login=%s, name=%s", userResp.ID, userResp.Login, userResp.Name)

	return &OAuthUserInfo{
		ProviderUID: strconv.FormatInt(userResp.ID, 10),
		Username:    userResp.Login,
		Nickname:    nickname,
		Email:       userResp.Email,
		Avatar:      userResp.AvatarURL,
	}, nil
}
