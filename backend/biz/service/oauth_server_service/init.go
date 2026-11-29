package oauth_server_service

import (
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/oauthserver"
	"sync"
	"time"
)

var (
	svc  *OAuthServerService
	once sync.Once
)

var (
	ErrUnauthorized        = code.Unauthorized
	ErrInvalidClient       = code.OAuthServerInvalidClient
	ErrInvalidRedirectURI  = code.OAuthServerInvalidRedirectURI
	ErrInvalidScope        = code.OAuthServerInvalidScope
	ErrInvalidCode         = code.OAuthServerInvalidCode
	ErrCodeExpired         = code.OAuthServerCodeExpired
	ErrCodeUsed            = code.OAuthServerCodeUsed
	ErrInvalidClientSecret = code.OAuthServerInvalidClientSecret
	ErrPKCEFailed          = code.OAuthServerPKCEFailed
	ErrAppDisabled         = code.OAuthServerAppDisabled
	ErrAccessDenied        = code.OAuthServerAccessDenied
	ErrRefreshTokenInvalid = code.OAuthServerRefreshTokenInvalid
	ErrTokenRevoked        = code.OAuthServerTokenRevoked
	ErrTokenExpired        = code.OAuthServerTokenExpired
)

type OAuthServerService struct {
	oauthAppRepo         oauthAppRepository
	authCodeRepo         authorizationCodeRepository
	refreshTokenRepo     refreshTokenRepository
	userRepo             userRepository
	authorizationCodeTTL time.Duration
	refreshTokenTTL      time.Duration
}

func New(opts Options) *OAuthServerService {
	defaults := defaultOptions()
	if opts.OAuthAppRepo == nil {
		opts.OAuthAppRepo = defaults.OAuthAppRepo
	}
	if opts.AuthorizationCodeRepo == nil {
		opts.AuthorizationCodeRepo = defaults.AuthorizationCodeRepo
	}
	if opts.RefreshTokenRepo == nil {
		opts.RefreshTokenRepo = defaults.RefreshTokenRepo
	}
	if opts.UserRepo == nil {
		opts.UserRepo = defaults.UserRepo
	}
	if opts.AuthorizationCodeTTL <= 0 {
		opts.AuthorizationCodeTTL = defaults.AuthorizationCodeTTL
		if globals.Cfg != nil && globals.Cfg.OAuthServer.AuthorizationCodeTTL > 0 {
			opts.AuthorizationCodeTTL = globals.Cfg.OAuthServer.AuthorizationCodeTTL
		}
	}
	if opts.RefreshTokenTTL <= 0 {
		opts.RefreshTokenTTL = defaults.RefreshTokenTTL
		if globals.Cfg != nil && globals.Cfg.OAuthServer.RefreshTokenTTL > 0 {
			opts.RefreshTokenTTL = globals.Cfg.OAuthServer.RefreshTokenTTL
		}
	}
	if opts.TokenConfig.Secret == "" && globals.Cfg != nil {
		opts.TokenConfig.Secret = globals.Cfg.Security.JWT.Secret
	}
	if opts.TokenConfig.Issuer == "" && globals.Cfg != nil {
		opts.TokenConfig.Issuer = globals.Cfg.Security.JWT.Issuer
	}
	if opts.TokenConfig.AccessTokenTTL <= 0 {
		if globals.Cfg != nil && globals.Cfg.OAuthServer.AccessTokenTTL > 0 {
			opts.TokenConfig.AccessTokenTTL = globals.Cfg.OAuthServer.AccessTokenTTL
		} else {
			opts.TokenConfig.AccessTokenTTL = time.Hour
		}
	}
	if opts.TokenConfig.Secret != "" {
		oauthserver.ConfigureToken(opts.TokenConfig)
	}

	return &OAuthServerService{
		oauthAppRepo:         opts.OAuthAppRepo,
		authCodeRepo:         opts.AuthorizationCodeRepo,
		refreshTokenRepo:     opts.RefreshTokenRepo,
		userRepo:             opts.UserRepo,
		authorizationCodeTTL: opts.AuthorizationCodeTTL,
		refreshTokenTTL:      opts.RefreshTokenTTL,
	}
}

func SetDefault(service *OAuthServerService) {
	svc = service
}

func Get() *OAuthServerService {
	if svc != nil {
		return svc
	}
	once.Do(func() {
		svc = New(Options{})
	})
	return svc
}
