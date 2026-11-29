package oauth_server_service

import (
	"context"
	"net/url"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/oauth_server"
	code2 "Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/oauthserver"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *OAuthServerService) ApproveAuthorize(ctx context.Context, c *app.RequestContext, req *oauth_server.ApproveAuthorizeReq) (*oauth_server.ApproveAuthorizeResp, int) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return nil, code2.Unauthorized
	}

	// client / redirect_uri 校验必须先于"拒绝授权"分支：拒绝分支同样会把
	// 用户带到 redirect_uri 上，不先校验就是一个登录态用户可触发的开放重定向。
	oauthApp := s.oauthAppRepo.FindActiveByClientId(ctx, req.ClientId)
	if oauthApp == nil {
		return nil, code2.OAuthServerInvalidClient
	}

	if oauthApp.RedirectUri != req.RedirectUri {
		return nil, code2.OAuthServerInvalidRedirectURI
	}

	if !req.Approved {
		redirectURL := buildRedirectURL(req.RedirectUri, "", req.State, "access_denied", "The user denied the request")
		return &oauth_server.ApproveAuthorizeResp{RedirectUrl: redirectURL}, code2.Success
	}

	requestedScope := "profile"
	if req.Scope != nil && *req.Scope != "" {
		requestedScope = *req.Scope
	}

	if !scopeAllowed(oauthApp.Scopes, requestedScope) {
		return nil, code2.OAuthServerInvalidScope
	}

	if req.CodeChallenge != nil && *req.CodeChallenge != "" {
		method := "S256"
		if req.CodeChallengeMethod != nil && *req.CodeChallengeMethod != "" {
			method = *req.CodeChallengeMethod
		}
		if !oauthserver.ValidCodeChallengeMethod(method) {
			return nil, code2.OAuthServerPKCEFailed
		}
	}

	code, err := oauthserver.GenerateAuthorizationCode()
	if err != nil {
		return nil, code2.OAuthServerAppCreateFailed
	}

	expiresAt := time.Now().Add(s.authorizationCodeTTL)

	authCode := &entity.OauthAuthorizationCode{
		Code:        code,
		ClientId:    req.ClientId,
		UserId:      userID,
		RedirectUri: req.RedirectUri,
		Scope:       requestedScope,
		ExpiresAt:   types.JsonTime(expiresAt),
		Used:        false,
	}

	if req.CodeChallenge != nil && *req.CodeChallenge != "" {
		authCode.CodeChallenge = zeronull.Text(*req.CodeChallenge)
		method := "S256"
		if req.CodeChallengeMethod != nil {
			method = *req.CodeChallengeMethod
		}
		authCode.CodeChallengeMethod = zeronull.Text(method)
	}

	if !s.authCodeRepo.Create(ctx, authCode) {
		return nil, code2.OAuthServerCodeCreateFailed
	}

	redirectURL := buildRedirectURL(req.RedirectUri, code, req.State, "", "")

	return &oauth_server.ApproveAuthorizeResp{RedirectUrl: redirectURL}, code2.Success
}

func buildRedirectURL(baseURL, code string, state *string, errCode, errDesc string) string {
	u, err := url.Parse(baseURL)
	if err != nil {
		return baseURL
	}

	q := u.Query()
	if code != "" {
		q.Set("code", code)
	}
	if state != nil && *state != "" {
		q.Set("state", *state)
	}
	if errCode != "" {
		q.Set("error", errCode)
		q.Set("error_description", errDesc)
	}
	u.RawQuery = q.Encode()
	return u.String()
}
