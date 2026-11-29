package admin_config_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminConfigService
	once sync.Once
)

type AdminConfigService struct {
	configRepo repo.ConfigRepo
}

func Get() *AdminConfigService {
	once.Do(func() {
		svc = &AdminConfigService{
			configRepo: repo.NewConfigRepo(),
		}
	})
	return svc
}
