package oauth_app_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/oauth_app"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *OAuthAppService) UpdateOAuthApp(ctx context.Context, c *app.RequestContext, req *oauth_app.UpdateOAuthAppReq) (*oauth_app.CommonResp, int) {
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

	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = zeronull.Text(*req.Description)
	}
	if req.Icon != nil {
		existing.Icon = zeronull.Text(*req.Icon)
	}
	if req.HomepageUrl != nil {
		existing.HomepageUrl = zeronull.Text(*req.HomepageUrl)
	}
	if req.RedirectUri != nil {
		existing.RedirectUri = *req.RedirectUri
	}
	if req.Scopes != nil {
		existing.Scopes = *req.Scopes
	}

	if !s.oauthAppRepo.Update(ctx, existing) {
		return nil, code.OAuthServerAppUpdateFailed
	}

	return &oauth_app.CommonResp{}, code.Success
}
