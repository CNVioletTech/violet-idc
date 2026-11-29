package oauth_app_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/oauth_app"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/oauthserver"
	"Printf/backend_template/pkg/password"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthAppService) ResetOAuthAppSecret(ctx context.Context, c *app.RequestContext, req *oauth_app.ResetOAuthAppSecretReq) (*oauth_app.ResetOAuthAppSecretResp, int) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return nil, code.Unauthorized
	}

	existing := s.oauthAppRepo.FindByID(ctx, req.AppId)
	if existing == nil {
		return nil, code.OAuthServerAppNotFound
	}
	if existing.UserId != userID {
		return nil, code.OAuthServerNotOwner
	}

	newSecret, err := oauthserver.GenerateClientSecret()
	if err != nil {
		return nil, code.OAuthServerAppUpdateFailed
	}

	secretHash, err := password.HashPassword(newSecret)
	if err != nil {
		return nil, code.OAuthServerAppUpdateFailed
	}

	existing.ClientSecretHash = secretHash
	if !s.oauthAppRepo.Update(ctx, existing) {
		return nil, code.OAuthServerAppUpdateFailed
	}

	return &oauth_app.ResetOAuthAppSecretResp{
		ClientSecret: newSecret,
	}, code.Success
}
