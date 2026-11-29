package tenant_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *TenantService
	once sync.Once
)

type TenantService struct {
	tenantRepo repo.TenantRepo
}

func Get() *TenantService {
	once.Do(func() {
		svc = &TenantService{
			tenantRepo: repo.NewTenantRepo(),
		}
	})
	return svc
}
