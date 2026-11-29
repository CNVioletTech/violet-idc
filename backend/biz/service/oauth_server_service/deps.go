package oauth_server_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/oauthserver"
)

type oauthAppRepository interface {
	FindActiveByClientId(ctx context.Context, clientId string) *entity.OauthApp
}

type authorizationCodeRepository interface {
	FindByCode(ctx context.Context, code string) *entity.OauthAuthorizationCode
	Create(ctx context.Context, oauthAuthorizationCode *entity.OauthAuthorizationCode) bool
	MarkUsed(ctx context.Context, id int64) bool
}

type refreshTokenRepository interface {
	FindByTokenHash(ctx context.Context, tokenHash string) *entity.OauthRefreshToken
	Create(ctx context.Context, oauthRefreshToken *entity.OauthRefreshToken) bool
	RevokeByTokenHash(ctx context.Context, tokenHash string) bool
}

type userRepository interface {
	FindByID(ctx context.Context, id int64) *entity.User
}

type Options struct {
	OAuthAppRepo          oauthAppRepository
	AuthorizationCodeRepo authorizationCodeRepository
	RefreshTokenRepo      refreshTokenRepository
	UserRepo              userRepository
	TokenConfig           oauthserver.TokenConfig
	AuthorizationCodeTTL  time.Duration
	RefreshTokenTTL       time.Duration
}

func defaultOptions() Options {
	return Options{
		OAuthAppRepo:          repo.NewOauthAppRepoWithPool(nil),
		AuthorizationCodeRepo: repo.NewOauthAuthorizationCodeRepoWithPool(nil),
		RefreshTokenRepo:      repo.NewOauthRefreshTokenRepoWithPool(nil),
		UserRepo:              repo.NewUserAuthAccessWithPool(nil),
		AuthorizationCodeTTL:  10 * time.Minute,
		RefreshTokenTTL:       30 * 24 * time.Hour,
	}
}
