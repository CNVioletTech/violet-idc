package oauth_app_service

import (
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"sync"
)

var (
	svc  *OAuthAppService
	once sync.Once
)

var (
	ErrUnauthorized    = code.Unauthorized
	ErrAppNotFound     = code.OAuthServerAppNotFound
	ErrAppCreateFailed = code.OAuthServerAppCreateFailed
	ErrAppUpdateFailed = code.OAuthServerAppUpdateFailed
	ErrAppDeleteFailed = code.OAuthServerAppDeleteFailed
	ErrNotOwner        = code.OAuthServerNotOwner
)

type OAuthAppService struct {
	oauthAppRepo repo.OauthAppRepo
}

func Get() *OAuthAppService {
	once.Do(func() {
		svc = &OAuthAppService{
			oauthAppRepo: repo.NewOauthAppRepo(),
		}
	})
	return svc
}
