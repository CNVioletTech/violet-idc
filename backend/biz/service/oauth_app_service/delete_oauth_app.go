package oauth_app_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/oauth_app"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthAppService) DeleteOAuthApp(ctx context.Context, c *app.RequestContext, req *oauth_app.DeleteOAuthAppReq) (*oauth_app.CommonResp, int) {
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

	if !s.oauthAppRepo.Delete(ctx, req.AppId) {
		return nil, code.OAuthServerAppDeleteFailed
	}

	return &oauth_app.CommonResp{}, code.Success
}
