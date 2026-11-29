package oauth_app_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/oauth_app"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthAppService) GetOAuthApp(ctx context.Context, c *app.RequestContext, req *oauth_app.GetOAuthAppReq) (*oauth_app.OAuthAppDetail, int) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return nil, code.Unauthorized
	}

	app := s.oauthAppRepo.FindByID(ctx, req.AppId)
	if app == nil {
		return nil, code.OAuthServerAppNotFound
	}

	if app.UserId != userID {
		return nil, code.OAuthServerNotOwner
	}

	return entityToDetail(app), code.Success
}
