package service_instance_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *ServiceInstanceService
	once sync.Once
)

type ServiceInstanceService struct {
	service_instanceRepo repo.ServiceInstanceRepo
}

func Get() *ServiceInstanceService {
	once.Do(func() {
		svc = &ServiceInstanceService{
			service_instanceRepo: repo.NewServiceInstanceRepo(),
		}
	})
	return svc
}
