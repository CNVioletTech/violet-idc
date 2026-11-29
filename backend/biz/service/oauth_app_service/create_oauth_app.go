package oauth_app_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/oauth_app"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/oauthserver"
	"Printf/backend_template/pkg/password"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *OAuthAppService) CreateOAuthApp(ctx context.Context, c *app.RequestContext, req *oauth_app.CreateOAuthAppReq) (*oauth_app.CreateOAuthAppResp, int) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return nil, code.Unauthorized
	}

	clientID, err := oauthserver.GenerateClientID()
	if err != nil {
		return nil, code.OAuthServerAppCreateFailed
	}

	clientSecret, err := oauthserver.GenerateClientSecret()
	if err != nil {
		return nil, code.OAuthServerAppCreateFailed
	}

	secretHash, err := password.HashPassword(clientSecret)
	if err != nil {
		return nil, code.OAuthServerAppCreateFailed
	}

	scopes := "profile"
	if req.Scopes != nil && *req.Scopes != "" {
		scopes = *req.Scopes
	}

	app := &entity.OauthApp{
		UserId:           userID,
		ClientId:         clientID,
		ClientSecretHash: secretHash,
		Name:             req.Name,
		RedirectUri:      req.RedirectUri,
		Scopes:           scopes,
		Status:           1,
	}

	if req.Description != nil {
		app.Description = zeronull.Text(*req.Description)
	}
	if req.Icon != nil {
		app.Icon = zeronull.Text(*req.Icon)
	}
	if req.HomepageUrl != nil {
		app.HomepageUrl = zeronull.Text(*req.HomepageUrl)
	}

	if !s.oauthAppRepo.Create(ctx, app) {
		return nil, code.OAuthServerAppCreateFailed
	}

	created := s.oauthAppRepo.FindByClientId(ctx, clientID)

	return &oauth_app.CreateOAuthAppResp{
		ClientId:     clientID,
		ClientSecret: clientSecret,
		App:          entityToDetail(created),
	}, code.Success
}

func entityToDetail(e *entity.OauthApp) *oauth_app.OAuthAppDetail {
	if e == nil {
		return nil
	}
	return &oauth_app.OAuthAppDetail{
		Id:          e.Id,
		ClientId:    e.ClientId,
		Name:        e.Name,
		Description: string(e.Description),
		Icon:        string(e.Icon),
		HomepageUrl: string(e.HomepageUrl),
		RedirectUri: e.RedirectUri,
		Scopes:      e.Scopes,
		Status:      int32(e.Status),
		CreatedAt:   time.Time(e.CreatedAt).Unix(),
		UpdatedAt:   time.Time(e.UpdatedAt).Unix(),
	}
}
