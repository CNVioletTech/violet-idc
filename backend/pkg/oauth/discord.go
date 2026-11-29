package oauth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"Printf/backend_template/pkg/httpx"

	json "github.com/goccy/go-json"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	discordAuthURL  = "https://discord.com/api/oauth2/authorize"
	discordTokenURL = "https://discord.com/api/oauth2/token"
	discordUserURL  = "https://discord.com/api/v10/oauth2/@me"
	discordCDNURL   = "https://cdn.discordapp.com"
	discordName     = "discord"
)

// DiscordProvider Discord OAuth 提供商
type DiscordProvider struct {
	clientID     string
	clientSecret string
}

// NewDiscordProvider 创建 Discord OAuth 提供商实例
func NewDiscordProvider(clientID, clientSecret string) *DiscordProvider {
	return &DiscordProvider{
		clientID:     clientID,
		clientSecret: clientSecret,
	}
}

// GetName 返回提供商名称
func (p *DiscordProvider) GetName() string {
	return discordName
}

// GetAuthURL 获取 Discord 授权 URL
func (p *DiscordProvider) GetAuthURL(state string, redirectURI string) string {
	params := url.Values{}
	params.Set("client_id", p.clientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("response_type", "code")
	params.Set("scope", "identify email")
	params.Set("state", state)

	return fmt.Sprintf("%s?%s", discordAuthURL, params.Encode())
}

// GetUserInfo 通过授权码获取 Discord 用户信息
func (p *DiscordProvider) GetUserInfo(ctx context.Context, code string, redirectURI string) (*OAuthUserInfo, error) {
	hlog.Infof("[OAuth:Discord] GetUserInfo: exchanging code for token, code_len=%d, redirect_uri=%s", len(code), redirectURI)

	accessToken, err := p.getAccessToken(ctx, code, redirectURI)
	if err != nil {
		hlog.Errorf("[OAuth:Discord] GetUserInfo: token exchange failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:Discord] GetUserInfo: token exchange success, fetching user info")

	userInfo, err := p.getUserInfo(ctx, accessToken)
	if err != nil {
		hlog.Errorf("[OAuth:Discord] GetUserInfo: user info fetch failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:Discord] GetUserInfo: success, uid=%s, username=%s", userInfo.ProviderUID, userInfo.Username)
	return userInfo, nil
}

// getAccessToken 通过授权码获取 access_token
func (p *DiscordProvider) getAccessToken(ctx context.Context, code string, redirectURI string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)

	req, err := http.NewRequestWithContext(ctx, "POST", discordTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(p.clientID, p.clientSecret)
	req.Header.Set("Accept", "application/json")

	hlog.Debugf("[OAuth:Discord] getAccessToken: requesting token from %s", discordTokenURL)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to request token: %w", err)
	}
	defer resp.Body.Close()

	hlog.Debugf("[OAuth:Discord] getAccessToken: response status=%d", resp.StatusCode)

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
		Error        string `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}

	if err := json.Unmarshal(body, &tokenResp); err != nil {
		hlog.Errorf("[OAuth:Discord] getAccessToken: failed to parse response: %v, body=%s", err, redactBody(body))
		return "", fmt.Errorf("failed to parse token response: %w", err)
	}

	if tokenResp.Error != "" {
		hlog.Errorf("[OAuth:Discord] getAccessToken: provider error: %s - %s", tokenResp.Error, tokenResp.ErrorDesc)
		return "", fmt.Errorf("%s: %s", tokenResp.Error, tokenResp.ErrorDesc)
	}

	if tokenResp.AccessToken == "" {
		hlog.Warnf("[OAuth:Discord] getAccessToken: empty access_token in response")
		return "", ErrInvalidCode
	}

	hlog.Debugf("[OAuth:Discord] getAccessToken: token obtained, scope=%s", tokenResp.Scope)
	return tokenResp.AccessToken, nil
}

// getUserInfo 通过 access_token 获取用户信息
func (p *DiscordProvider) getUserInfo(ctx context.Context, accessToken string) (*OAuthUserInfo, error) {
	hlog.Debugf("[OAuth:Discord] getUserInfo: requesting user info from %s", discordUserURL)

	req, err := http.NewRequestWithContext(ctx, "GET", discordUserURL, nil)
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

	hlog.Debugf("[OAuth:Discord] getUserInfo: response status=%d", resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		hlog.Errorf("[OAuth:Discord] getUserInfo: unexpected status code: %d", resp.StatusCode)
		return nil, ErrGetUserInfoFailed
	}

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var oauthResp struct {
		User struct {
			ID            string `json:"id"`
			Username      string `json:"username"`
			GlobalName    string `json:"global_name"`
			Discriminator string `json:"discriminator"`
			Email         string `json:"email"`
			Avatar        string `json:"avatar"`
		} `json:"user"`
	}

	if err := json.Unmarshal(body, &oauthResp); err != nil {
		hlog.Errorf("[OAuth:Discord] getUserInfo: failed to parse response: %v", err)
		return nil, fmt.Errorf("failed to parse user info: %w", err)
	}

	userResp := oauthResp.User
	hlog.Debugf("[OAuth:Discord] getUserInfo: parsed user: id=%s, username=%s, global_name=%s",
		userResp.ID, userResp.Username, userResp.GlobalName)

	// 构建头像 URL
	var avatarURL string
	if userResp.Avatar != "" {
		// 判断是否为 GIF 格式
		ext := "png"
		if strings.HasPrefix(userResp.Avatar, "a_") {
			ext = "gif"
		}
		avatarURL = fmt.Sprintf("%s/avatars/%s/%s.%s", discordCDNURL, userResp.ID, userResp.Avatar, ext)
	} else {
		// 使用默认头像
		// Discord 默认头像基于 discriminator 或 user_id
		defaultIndex := 0
		if userResp.Discriminator != "0" && userResp.Discriminator != "" {
			// 旧用户系统
			fmt.Sscanf(userResp.Discriminator, "%d", &defaultIndex)
			defaultIndex = defaultIndex % 5
		} else {
			// 新用户系统 - 基于 user_id
			var id int64
			fmt.Sscanf(userResp.ID, "%d", &id)
			defaultIndex = int((id >> 22) % 6)
		}
		avatarURL = fmt.Sprintf("%s/embed/avatars/%d.png", discordCDNURL, defaultIndex)
	}

	// 优先使用 global_name，其次使用 username
	nickname := userResp.GlobalName
	if nickname == "" {
		nickname = userResp.Username
	}

	return &OAuthUserInfo{
		ProviderUID: userResp.ID,
		Username:    userResp.ID,
		Nickname:    nickname,
		Email:       userResp.Email,
		Avatar:      avatarURL,
	}, nil
}
