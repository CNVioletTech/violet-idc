package auth_service

import (
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/mq"
	"sync"
)

var (
	svc  *AuthService
	once sync.Once
)

type AuthService struct {
	userRepo      userRepository
	userOauthRepo userOAuthRepository
	accounts      accountLookup
	oauthManager  oauthManager
	oauthConfig   *config.OAuthConfig
	jwtSecret     string
	messageQueue  mq.MessageQueue
	eventSource   string
	fx            sideEffects
}

func New(opts Options) *AuthService {
	defaults := defaultOptions()
	if opts.UserRepo == nil {
		opts.UserRepo = defaults.UserRepo
	}
	if opts.UserOauthRepo == nil {
		opts.UserOauthRepo = defaults.UserOauthRepo
	}
	if opts.AccountLookup == nil {
		opts.AccountLookup = defaults.AccountLookup
	}
	if opts.OAuthManager == nil {
		opts.OAuthManager = defaults.OAuthManager
	}
	if opts.OAuthConfig == nil && globals.Cfg != nil {
		opts.OAuthConfig = &globals.Cfg.OAuth
	}
	if opts.JWTSecret == "" && globals.Cfg != nil {
		opts.JWTSecret = globals.Cfg.Security.JWT.Secret
	}
	if opts.EventSource == "" {
		opts.EventSource = defaults.EventSource
	}

	return &AuthService{
		userRepo:      opts.UserRepo,
		userOauthRepo: opts.UserOauthRepo,
		accounts:      opts.AccountLookup,
		oauthManager:  opts.OAuthManager,
		oauthConfig:   opts.OAuthConfig,
		jwtSecret:     opts.JWTSecret,
		messageQueue:  opts.MessageQueue,
		eventSource:   opts.EventSource,
		fx:            defaultSideEffects(),
	}
}

func SetDefault(service *AuthService) {
	svc = service
}

func Get() *AuthService {
	if svc != nil {
		return svc
	}
	once.Do(func() {
		svc = New(Options{})
	})
	return svc
}
