package usage_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *UsageService
	once sync.Once
)

type UsageService struct {
	usageRepo repo.UsageRepo
}

func Get() *UsageService {
	once.Do(func() {
		svc = &UsageService{
			usageRepo: repo.NewUsageRepo(),
		}
	})
	return svc
}
