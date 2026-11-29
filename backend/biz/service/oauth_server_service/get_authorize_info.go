package oauth_server_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/hertz/oauth_server"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthServerService) GetAuthorizeInfo(ctx context.Context, c *app.RequestContext, req *oauth_server.GetAuthorizeInfoReq) (*oauth_server.GetAuthorizeInfoResp, int) {
	oauthApp := s.oauthAppRepo.FindActiveByClientId(ctx, req.ClientId)
	if oauthApp == nil {
		return nil, code.OAuthServerInvalidClient
	}

	if oauthApp.RedirectUri != req.RedirectUri {
		return nil, code.OAuthServerInvalidRedirectURI
	}

	requestedScope := "profile"
	if req.Scope != nil && *req.Scope != "" {
		requestedScope = *req.Scope
	}

	if !scopeAllowed(oauthApp.Scopes, requestedScope) {
		return nil, code.OAuthServerInvalidScope
	}

	return &oauth_server.GetAuthorizeInfoResp{
		App: &oauth_server.OAuthAppInfo{
			ClientId:    oauthApp.ClientId,
			Name:        oauthApp.Name,
			Description: string(oauthApp.Description),
			Icon:        string(oauthApp.Icon),
			HomepageUrl: string(oauthApp.HomepageUrl),
			Scopes:      oauthApp.Scopes,
		},
		Scope: requestedScope,
	}, code.Success
}

// scopeAllowed 检查请求的 scope 是否在允许范围内
func scopeAllowed(allowedScopes, requestedScope string) bool {
	allowed := strings.Split(allowedScopes, ",")
	requested := strings.Split(requestedScope, ",")

	allowedSet := make(map[string]bool, len(allowed))
	for _, s := range allowed {
		allowedSet[strings.TrimSpace(s)] = true
	}

	for _, s := range requested {
		if !allowedSet[strings.TrimSpace(s)] {
			return false
		}
	}
	return true
}
