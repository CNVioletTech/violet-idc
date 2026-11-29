package app

import (
	"Printf/backend_template/biz/model/repo"
	oauthserverservice "Printf/backend_template/biz/service/oauth_server_service"
	"Printf/backend_template/pkg/oauthserver"
)

// OAuthServerDomain 聚合 OAuth Server 域的显式依赖。
type OAuthServerDomain struct {
	Service          *oauthserverservice.OAuthServerService
	OAuthAppRepo     repo.OauthAppRepo
	AuthCodeRepo     repo.OauthAuthorizationCodeRepo
	RefreshTokenRepo repo.OauthRefreshTokenRepo
	UserRepo         repo.UserAuthAccess
}

// ConfigureOAuthServerDomain 装配 OAuth Server 服务与 token 配置。
func ConfigureOAuthServerDomain(runtime *Runtime) *OAuthServerDomain {
	var oauthAppRepo repo.OauthAppRepo
	var authCodeRepo repo.OauthAuthorizationCodeRepo
	var refreshTokenRepo repo.OauthRefreshTokenRepo
	var userRepo repo.UserAuthAccess

	if runtime != nil && runtime.DB != nil {
		oauthAppRepo = repo.NewOauthAppRepoWithPool(runtime.DB.Pool)
		authCodeRepo = repo.NewOauthAuthorizationCodeRepoWithPool(runtime.DB.Pool)
		refreshTokenRepo = repo.NewOauthRefreshTokenRepoWithPool(runtime.DB.Pool)
		userRepo = repo.NewUserAuthAccessWithPool(runtime.DB.Pool)
	} else {
		oauthAppRepo = repo.NewOauthAppRepoWithPool(nil)
		authCodeRepo = repo.NewOauthAuthorizationCodeRepoWithPool(nil)
		refreshTokenRepo = repo.NewOauthRefreshTokenRepoWithPool(nil)
		userRepo = repo.NewUserAuthAccessWithPool(nil)
	}

	opts := oauthserverservice.Options{
		OAuthAppRepo:          oauthAppRepo,
		AuthorizationCodeRepo: authCodeRepo,
		RefreshTokenRepo:      refreshTokenRepo,
		UserRepo:              userRepo,
	}
	if runtime != nil && runtime.Config != nil {
		opts.TokenConfig = oauthserver.TokenConfig{
			Secret:         runtime.Config.Security.JWT.Secret,
			Issuer:         runtime.Config.Security.JWT.Issuer,
			AccessTokenTTL: runtime.Config.OAuthServer.AccessTokenTTL,
		}
		opts.AuthorizationCodeTTL = runtime.Config.OAuthServer.AuthorizationCodeTTL
		opts.RefreshTokenTTL = runtime.Config.OAuthServer.RefreshTokenTTL
	}

	service := oauthserverservice.New(opts)
	oauthserverservice.SetDefault(service)

	return &OAuthServerDomain{
		Service:          service,
		OAuthAppRepo:     oauthAppRepo,
		AuthCodeRepo:     authCodeRepo,
		RefreshTokenRepo: refreshTokenRepo,
		UserRepo:         userRepo,
	}
}
