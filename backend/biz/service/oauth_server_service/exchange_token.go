package oauth_server_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/oauth_server"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/oauthserver"
	"Printf/backend_template/pkg/password"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthServerService) ExchangeToken(ctx context.Context, c *app.RequestContext, req *oauth_server.OAuthTokenReq) (*oauth_server.OAuthTokenResp, int) {
	oauthApp := s.oauthAppRepo.FindActiveByClientId(ctx, req.ClientId)
	if oauthApp == nil {
		return nil, code.OAuthServerInvalidClient
	}

	if !password.CheckPassword(req.ClientSecret, oauthApp.ClientSecretHash) {
		return nil, code.OAuthServerInvalidClientSecret
	}

	switch req.GrantType {
	case "authorization_code":
		return s.exchangeAuthorizationCode(ctx, oauthApp, req)
	case "refresh_token":
		return s.exchangeRefreshToken(ctx, oauthApp, req)
	default:
		return nil, code.OAuthServerInvalidCode
	}
}

func (s *OAuthServerService) exchangeAuthorizationCode(ctx context.Context, oauthApp *entity.OauthApp, req *oauth_server.OAuthTokenReq) (*oauth_server.OAuthTokenResp, int) {
	if req.Code == nil || *req.Code == "" {
		return nil, code.OAuthServerInvalidCode
	}

	authCode := s.authCodeRepo.FindByCode(ctx, *req.Code)
	if authCode == nil {
		return nil, code.OAuthServerInvalidCode
	}

	if authCode.Used {
		return nil, code.OAuthServerCodeUsed
	}

	if time.Time(authCode.ExpiresAt).Before(time.Now()) {
		return nil, code.OAuthServerCodeExpired
	}

	if authCode.ClientId != req.ClientId {
		return nil, code.OAuthServerInvalidClient
	}

	// redirect_uri 缺失即拒（RFC 6749 §4.1.3：授权请求带了 redirect_uri 时，
	// 换令牌必须原样再带一次）。
	//
	// 原先是 `req.RedirectUri != nil && ...`，即不带就跳过比对 —— 这正好把
	// 这项校验存在的意义抹掉了：授权码泄露（Referer、日志、开放重定向）之后，
	// 攻击者只要**不带** redirect_uri 就能拿走令牌，比对形同虚设。
	if req.RedirectUri == nil || *req.RedirectUri != authCode.RedirectUri {
		return nil, code.OAuthServerInvalidRedirectURI
	}

	// PKCE 验证
	if string(authCode.CodeChallenge) != "" {
		if req.CodeVerifier == nil || *req.CodeVerifier == "" {
			return nil, code.OAuthServerPKCEFailed
		}
		if !oauthserver.VerifyPKCE(*req.CodeVerifier, string(authCode.CodeChallenge), string(authCode.CodeChallengeMethod)) {
			return nil, code.OAuthServerPKCEFailed
		}
	}

	// 原子认领授权码：并发/重放时只有一方成功，失败方一律拒发令牌。
	// 上面的 authCode.Used 只是快速路径，真正的一次性由此处 MarkUsed 的条件更新保证。
	if !s.authCodeRepo.MarkUsed(ctx, authCode.Id) {
		return nil, code.OAuthServerCodeUsed
	}

	accessToken, expiresIn, err := oauthserver.GenerateAccessToken(authCode.UserId, req.ClientId, authCode.Scope)
	if err != nil {
		return nil, code.OAuthServerAppCreateFailed
	}

	refreshToken, err := oauthserver.GenerateRefreshToken()
	if err != nil {
		return nil, code.OAuthServerAppCreateFailed
	}

	refreshExpiresAt := time.Now().Add(s.refreshTokenTTL)

	rt := &entity.OauthRefreshToken{
		TokenHash: oauthserver.HashToken(refreshToken),
		ClientId:  req.ClientId,
		UserId:    authCode.UserId,
		Scope:     authCode.Scope,
		ExpiresAt: types.JsonTime(refreshExpiresAt),
		Revoked:   false,
	}
	// 落库失败就不能把 refresh_token 发出去：发了等于给对方一串
	// 永远换不回令牌的字符串，客户端下次刷新时得到"无效令牌"，
	// 用户被莫名其妙地踢出登录，而日志里什么线索都没有。
	if !s.refreshTokenRepo.Create(ctx, rt) {
		return nil, code.OAuthServerAppCreateFailed
	}

	return &oauth_server.OAuthTokenResp{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    expiresIn,
		RefreshToken: refreshToken,
		Scope:        authCode.Scope,
	}, code.Success
}

func (s *OAuthServerService) exchangeRefreshToken(ctx context.Context, oauthApp *entity.OauthApp, req *oauth_server.OAuthTokenReq) (*oauth_server.OAuthTokenResp, int) {
	if req.RefreshToken == nil || *req.RefreshToken == "" {
		return nil, code.OAuthServerRefreshTokenInvalid
	}

	tokenHash := oauthserver.HashToken(*req.RefreshToken)
	rt := s.refreshTokenRepo.FindByTokenHash(ctx, tokenHash)
	if rt == nil {
		return nil, code.OAuthServerRefreshTokenInvalid
	}

	if rt.Revoked {
		return nil, code.OAuthServerTokenRevoked
	}

	if time.Time(rt.ExpiresAt).Before(time.Now()) {
		return nil, code.OAuthServerTokenExpired
	}

	if rt.ClientId != req.ClientId {
		return nil, code.OAuthServerInvalidClient
	}

	// 撤销旧的 refresh token
	s.refreshTokenRepo.RevokeByTokenHash(ctx, tokenHash)

	accessToken, expiresIn, err := oauthserver.GenerateAccessToken(rt.UserId, req.ClientId, rt.Scope)
	if err != nil {
		return nil, code.OAuthServerAppCreateFailed
	}

	newRefreshToken, err := oauthserver.GenerateRefreshToken()
	if err != nil {
		return nil, code.OAuthServerAppCreateFailed
	}

	refreshExpiresAt := time.Now().Add(s.refreshTokenTTL)

	newRT := &entity.OauthRefreshToken{
		TokenHash: oauthserver.HashToken(newRefreshToken),
		ClientId:  req.ClientId,
		UserId:    rt.UserId,
		Scope:     rt.Scope,
		ExpiresAt: types.JsonTime(refreshExpiresAt),
		Revoked:   false,
	}
	// 同上：旧令牌上面已经撤销了，新令牌再落库失败的话客户端手里
	// 两串都是废的，只能重新走一遍授权。这里必须显式报错。
	if !s.refreshTokenRepo.Create(ctx, newRT) {
		return nil, code.OAuthServerAppCreateFailed
	}

	return &oauth_server.OAuthTokenResp{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    expiresIn,
		RefreshToken: newRefreshToken,
		Scope:        rt.Scope,
	}, code.Success
}
