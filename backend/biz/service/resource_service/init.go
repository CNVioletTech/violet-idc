package resource_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *ResourceService
	once sync.Once
)

type ResourceService struct {
	resourceRepo repo.ResourceRepo
}

func Get() *ResourceService {
	once.Do(func() {
		svc = &ResourceService{
			resourceRepo: repo.NewResourceRepo(),
		}
	})
	return svc
}
