package admin_organization_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminOrganizationService
	once sync.Once
)

type AdminOrganizationService struct {
	organizationRepo repo.OrganizationRepo
}

func Get() *AdminOrganizationService {
	once.Do(func() {
		svc = &AdminOrganizationService{
			organizationRepo: repo.NewOrganizationRepo(),
		}
	})
	return svc
}
