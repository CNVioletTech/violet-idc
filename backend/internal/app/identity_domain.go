package app

import (
	"fmt"

	"Printf/backend_template/biz/model/repo"
	authservice "Printf/backend_template/biz/service/auth_service"
	"Printf/backend_template/pkg/oauth"
)

// IdentityDomain 聚合认证域的显式依赖。
type IdentityDomain struct {
	AuthService   *authservice.AuthService
	UserRepo      repo.UserAuthAccess
	UserOauthRepo repo.UserOauthAuthAccess
}

// ConfigureIdentityDomain 初始化 OAuth provider 并装配 auth 域默认服务。
func ConfigureIdentityDomain(runtime *Runtime) (*IdentityDomain, error) {
	if runtime != nil && runtime.Config != nil {
		if err := oauth.Init(&runtime.Config.OAuth); err != nil {
			return nil, fmt.Errorf("init oauth: %w", err)
		}
	}

	var userRepo repo.UserAuthAccess
	var userOauthRepo repo.UserOauthAuthAccess
	if runtime != nil && runtime.DB != nil {
		userRepo = repo.NewUserAuthAccessWithPool(runtime.DB.Pool)
		userOauthRepo = repo.NewUserOauthAuthAccessWithPool(runtime.DB.Pool)
	} else {
		userRepo = repo.NewUserAuthAccessWithPool(nil)
		userOauthRepo = repo.NewUserOauthAuthAccessWithPool(nil)
	}

	opts := authservice.Options{
		UserRepo:      userRepo,
		UserOauthRepo: userOauthRepo,
		OAuthManager:  oauth.GetManager(),
		MessageQueue:  runtime.MQ,
		EventSource:   runtime.Config.Project.Name + "/identity",
		OAuthConfig:   &runtime.Config.OAuth,
		JWTSecret:     runtime.Config.Security.JWT.Secret,
	}
	authSvc := authservice.New(opts)
	authservice.SetDefault(authSvc)

	return &IdentityDomain{
		AuthService:   authSvc,
		UserRepo:      userRepo,
		UserOauthRepo: userOauthRepo,
	}, nil
}
