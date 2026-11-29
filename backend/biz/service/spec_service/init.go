package spec_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *SpecService
	once sync.Once
)

type SpecService struct {
	specRepo repo.SpecRepo
}

func Get() *SpecService {
	once.Do(func() {
		svc = &SpecService{
			specRepo: repo.NewSpecRepo(),
		}
	})
	return svc
}
