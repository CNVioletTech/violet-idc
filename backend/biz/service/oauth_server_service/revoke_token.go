package oauth_server_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/oauth_server"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/oauthserver"
	"Printf/backend_template/pkg/password"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthServerService) RevokeToken(ctx context.Context, c *app.RequestContext, req *oauth_server.OAuthRevokeReq) (*oauth_server.CommonResp, int) {
	oauthApp := s.oauthAppRepo.FindActiveByClientId(ctx, req.ClientId)
	if oauthApp == nil {
		return nil, code.OAuthServerInvalidClient
	}

	if !password.CheckPassword(req.ClientSecret, oauthApp.ClientSecretHash) {
		return nil, code.OAuthServerInvalidClientSecret
	}

	tokenHash := oauthserver.HashToken(req.Token)
	s.refreshTokenRepo.RevokeByTokenHash(ctx, tokenHash)

	return &oauth_server.CommonResp{}, code.Success
}
