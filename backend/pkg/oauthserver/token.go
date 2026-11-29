package oauthserver

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

const (
	ClaimTokenType = "token_type"
	ClaimClientID  = "client_id"
	ClaimScope     = "scope"
	ClaimUserID    = "sub"

	TokenTypeOAuth = "oauth"
)

type OAuthClaims struct {
	jwt.RegisteredClaims
	TokenType string `json:"token_type"`
	ClientID  string `json:"client_id"`
	Scope     string `json:"scope"`
	UserID    int64  `json:"sub,string"`
}

// TokenConfig 承载 OAuth access token 的签发与校验配置。
type TokenConfig struct {
	Secret         string
	Issuer         string
	AccessTokenTTL time.Duration
}

var (
	tokenConfigMu sync.RWMutex
	tokenConfig   TokenConfig
)

// ConfigureToken 设置 OAuth access token 的运行时配置。
func ConfigureToken(cfg TokenConfig) {
	tokenConfigMu.Lock()
	tokenConfig = cfg
	tokenConfigMu.Unlock()
}

func currentTokenConfig() TokenConfig {
	tokenConfigMu.RLock()
	cfg := tokenConfig
	tokenConfigMu.RUnlock()
	return cfg
}

// GenerateAccessToken 生成 OAuth2 access token (JWT)
func GenerateAccessToken(userID int64, clientID, scope string) (string, int64, error) {
	cfg := currentTokenConfig()
	if cfg.Secret == "" {
		return "", 0, fmt.Errorf("oauth token secret is not configured")
	}
	if cfg.AccessTokenTTL <= 0 {
		return "", 0, fmt.Errorf("oauth access token ttl is not configured")
	}

	ttl := cfg.AccessTokenTTL
	expiresIn := int64(ttl.Seconds())

	claims := OAuthClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    cfg.Issuer,
		},
		TokenType: TokenTypeOAuth,
		ClientID:  clientID,
		Scope:     scope,
		UserID:    userID,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(cfg.Secret))
	if err != nil {
		return "", 0, fmt.Errorf("failed to sign token: %w", err)
	}

	return tokenString, expiresIn, nil
}

// ValidateAccessToken 验证 OAuth2 access token，返回 claims
func ValidateAccessToken(tokenString string) (*OAuthClaims, error) {
	cfg := currentTokenConfig()
	if cfg.Secret == "" {
		return nil, fmt.Errorf("oauth token secret is not configured")
	}

	secret := []byte(cfg.Secret)

	token, err := jwt.ParseWithClaims(tokenString, &OAuthClaims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return secret, nil
	})
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*OAuthClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}

	if claims.TokenType != TokenTypeOAuth {
		return nil, fmt.Errorf("not an oauth token")
	}

	return claims, nil
}

// GenerateRefreshToken 生成不透明的 refresh token
func GenerateRefreshToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// HashToken 对 token 进行 SHA256 哈希（用于数据库存储）
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// GenerateClientID 生成客户端 ID
func GenerateClientID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// GenerateClientSecret 生成客户端密钥
func GenerateClientSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
