package oauth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"

	json "github.com/goccy/go-json"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	bilibiliAuthURL       = "https://passport.bilibili.com/register/pc_oauth2.html"
	bilibiliTokenURL      = "https://api.bilibili.com/x/account-oauth2/v1/token"
	bilibiliUserURL       = "https://member.bilibili.com/arcopen/fn/user/account/info"
	bilibiliName          = "bilibili"
	bilibiliEmptyBodyMD5  = "d41d8cd98f00b204e9800998ecf8427e"
	bilibiliSignVersion   = "2.0"
	bilibiliSignMethod    = "HMAC-SHA256"
	bilibiliHeaderAccept  = "Accept"
	bilibiliHeaderContent = "Content-Type"
	bilibiliHeaderToken   = "Access-Token"
	bilibiliHeaderAuth    = "Authorization"
	bilibiliHeaderKeyID   = "X-Bili-Accesskeyid"
	bilibiliHeaderMD5     = "X-Bili-Content-Md5"
	bilibiliHeaderMethod  = "X-Bili-Signature-Method"
	bilibiliHeaderNonce   = "X-Bili-Signature-Nonce"
	bilibiliHeaderVersion = "X-Bili-Signature-Version"
	bilibiliHeaderTs      = "X-Bili-Timestamp"

	// 签名用的 key 使用小写
	bilibiliSignKeyAccessKeyID     = "x-bili-accesskeyid"
	bilibiliSignKeyContentMD5      = "x-bili-content-md5"
	bilibiliSignKeySignatureMethod = "x-bili-signature-method"
	bilibiliSignKeySignatureNonce  = "x-bili-signature-nonce"
	bilibiliSignKeySignatureVer    = "x-bili-signature-version"
	bilibiliSignKeyTimestamp       = "x-bili-timestamp"
)

// bilibiliSignV2 对 x-bili-* 头按字典序拼接后做 HMAC-SHA256，hex 输出。参与签名的 key 使用小写。
func bilibiliSignV2(clientSecret string, xBiliHeaders map[string]string) string {
	keys := make([]string, 0, len(xBiliHeaders))
	for k := range xBiliHeaders {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(xBiliHeaders[k])
	}
	mac := hmac.New(sha256.New, []byte(clientSecret))
	mac.Write([]byte(b.String()))
	return hex.EncodeToString(mac.Sum(nil))
}

// BilibiliProvider Bilibili OAuth 提供商
type BilibiliProvider struct {
	clientID     string // Bilibili 开放平台的 client_id
	clientSecret string // Bilibili 开放平台的 client_secret
}

// NewBilibiliProvider 创建 Bilibili OAuth 提供商实例
func NewBilibiliProvider(clientID, clientSecret string) *BilibiliProvider {
	return &BilibiliProvider{
		clientID:     clientID,
		clientSecret: clientSecret,
	}
}

// GetName 返回提供商名称
func (p *BilibiliProvider) GetName() string {
	return bilibiliName
}

// GetAuthURL 获取 Bilibili 授权 URL
func (p *BilibiliProvider) GetAuthURL(state string, redirectURI string) string {
	params := url.Values{}
	params.Set("client_id", p.clientID)
	params.Set("response_type", "code")
	params.Set("redirect_uri", redirectURI)
	params.Set("state", state)

	return fmt.Sprintf("%s?%s", bilibiliAuthURL, params.Encode())
}

// GetUserInfo 通过授权码获取 Bilibili 用户信息
func (p *BilibiliProvider) GetUserInfo(ctx context.Context, code string, redirectURI string) (*OAuthUserInfo, error) {
	hlog.Infof("[OAuth:Bilibili] GetUserInfo: exchanging code for token, code_len=%d, redirect_uri=%s", len(code), redirectURI)

	accessToken, err := p.getAccessToken(ctx, code, redirectURI)
	if err != nil {
		hlog.Errorf("[OAuth:Bilibili] GetUserInfo: token exchange failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:Bilibili] GetUserInfo: token exchange success, fetching user info")

	userInfo, err := p.getUserInfo(ctx, accessToken)
	if err != nil {
		hlog.Errorf("[OAuth:Bilibili] GetUserInfo: user info fetch failed: %v", err)
		return nil, err
	}
	hlog.Infof("[OAuth:Bilibili] GetUserInfo: success, openid=%s, name=%s", userInfo.ProviderUID, userInfo.Username)
	return userInfo, nil
}

// getAccessToken 通过授权码获取 access_token
func (p *BilibiliProvider) getAccessToken(ctx context.Context, code string, redirectURI string) (string, error) {
	hlog.Debugf("[OAuth:Bilibili] getAccessToken: requesting token from %s", bilibiliTokenURL)

	data := url.Values{}
	data.Set("client_id", p.clientID)
	data.Set("client_secret", p.clientSecret)
	data.Set("grant_type", "authorization_code")
	data.Set("code", code)
	data.Set("redirect_uri", redirectURI)

	req, err := http.NewRequestWithContext(ctx, "POST", bilibiliTokenURL, strings.NewReader(data.Encode()))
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

	hlog.Debugf("[OAuth:Bilibili] getAccessToken: response status=%d", resp.StatusCode)

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var tokenResp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			AccessToken  string `json:"access_token"`
			ExpiresIn    int    `json:"expires_in"`
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &tokenResp); err != nil {
		hlog.Errorf("[OAuth:Bilibili] getAccessToken: failed to parse response: %v, body=%s", err, redactBody(body))
		return "", fmt.Errorf("failed to parse token response: %w", err)
	}

	if tokenResp.Code != 0 {
		hlog.Errorf("[OAuth:Bilibili] getAccessToken: provider error: code=%d, message=%s", tokenResp.Code, tokenResp.Message)
		return "", fmt.Errorf("bilibili oauth error %d: %s", tokenResp.Code, tokenResp.Message)
	}

	if tokenResp.Data.AccessToken == "" {
		hlog.Warnf("[OAuth:Bilibili] getAccessToken: empty access_token in response")
		return "", ErrInvalidCode
	}

	hlog.Debugf("[OAuth:Bilibili] getAccessToken: token obtained, expires_in=%d", tokenResp.Data.ExpiresIn)
	return tokenResp.Data.AccessToken, nil
}

// getUserInfo 通过 access_token 获取用户公开信息
func (p *BilibiliProvider) getUserInfo(ctx context.Context, accessToken string) (*OAuthUserInfo, error) {
	hlog.Debugf("[OAuth:Bilibili] getUserInfo: requesting user info from %s", bilibiliUserURL)

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := strconv.FormatInt(time.Now().UnixNano(), 10)

	xBiliForSign := map[string]string{
		bilibiliSignKeyAccessKeyID:     p.clientID,
		bilibiliSignKeyContentMD5:      bilibiliEmptyBodyMD5,
		bilibiliSignKeySignatureMethod: bilibiliSignMethod,
		bilibiliSignKeySignatureNonce:  nonce,
		bilibiliSignKeySignatureVer:    bilibiliSignVersion,
		bilibiliSignKeyTimestamp:       ts,
	}
	sign := bilibiliSignV2(p.clientSecret, xBiliForSign)

	req, err := http.NewRequestWithContext(ctx, "GET", bilibiliUserURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set(bilibiliHeaderAccept, "application/json")
	req.Header.Set(bilibiliHeaderContent, "application/json")
	req.Header.Set(bilibiliHeaderToken, accessToken)
	req.Header.Set(bilibiliHeaderAuth, sign)
	req.Header.Set(bilibiliHeaderKeyID, p.clientID)
	req.Header.Set(bilibiliHeaderMD5, bilibiliEmptyBodyMD5)
	req.Header.Set(bilibiliHeaderMethod, bilibiliSignMethod)
	req.Header.Set(bilibiliHeaderNonce, nonce)
	req.Header.Set(bilibiliHeaderVersion, bilibiliSignVersion)
	req.Header.Set(bilibiliHeaderTs, ts)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to request user info: %w", err)
	}
	defer resp.Body.Close()

	hlog.Debugf("[OAuth:Bilibili] getUserInfo: response status=%d", resp.StatusCode)

	body, err := httpx.ReadLimited(resp.Body, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var userResp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Name   string `json:"name"`
			Face   string `json:"face"`
			Openid string `json:"openid"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &userResp); err != nil {
		hlog.Errorf("[OAuth:Bilibili] getUserInfo: failed to parse response: %v", err)
		return nil, fmt.Errorf("failed to parse user info: %w", err)
	}

	if userResp.Code != 0 {
		hlog.Errorf("[OAuth:Bilibili] getUserInfo: provider error: code=%d, message=%s", userResp.Code, userResp.Message)
		return nil, fmt.Errorf("bilibili get user info error %d: %s", userResp.Code, userResp.Message)
	}

	hlog.Debugf("[OAuth:Bilibili] getUserInfo: parsed user: openid=%s, name=%s", userResp.Data.Openid, userResp.Data.Name)

	return &OAuthUserInfo{
		ProviderUID: userResp.Data.Openid,
		Username:    userResp.Data.Name,
		Nickname:    userResp.Data.Name,
		Email:       "",
		Avatar:      userResp.Data.Face,
	}, nil
}
