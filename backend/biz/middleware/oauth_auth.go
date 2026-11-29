package middleware

import (
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/oauthserver"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
)

const (
	oauthUserIDKey = "oauth_user_id"
	oauthScopeKey  = "oauth_scope"
	oauthClientKey = "oauth_client_id"
)

// OAuthBearerAuth 验证 OAuth2 Bearer Token 的中间件
func OAuthBearerAuth() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		authHeader := string(c.GetHeader("Authorization"))
		if authHeader == "" {
			utils.Unauthorized(ctx, c)
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			utils.Unauthorized(ctx, c)
			c.Abort()
			return
		}

		claims, err := oauthserver.ValidateAccessToken(parts[1])
		if err != nil {
			utils.Unauthorized(ctx, c)
			c.Abort()
			return
		}

		c.Set(oauthUserIDKey, claims.UserID)
		c.Set(oauthScopeKey, claims.Scope)
		c.Set(oauthClientKey, claims.ClientID)
		c.Next(ctx)
	}
}

// GetOAuthUserIDFromContext 从 OAuth token 中提取 user_id
func GetOAuthUserIDFromContext(c *app.RequestContext) (int64, bool) {
	v, exists := c.Get(oauthUserIDKey)
	if !exists {
		return 0, false
	}
	id, ok := v.(int64)
	return id, ok
}

// GetOAuthScopeFromContext 从 OAuth token 中提取 scope
func GetOAuthScopeFromContext(c *app.RequestContext) (string, bool) {
	v, exists := c.Get(oauthScopeKey)
	if !exists {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// GetOAuthClientIDFromContext 从 OAuth token 中提取 client_id
func GetOAuthClientIDFromContext(c *app.RequestContext) (string, bool) {
	v, exists := c.Get(oauthClientKey)
	if !exists {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}
