package pricing_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *PricingService
	once sync.Once
)

type PricingService struct {
	pricingRepo repo.PricingRepo
	specRepo    repo.SpecRepo
}

func Get() *PricingService {
	once.Do(func() {
		svc = &PricingService{
			pricingRepo: repo.NewPricingRepo(),
			specRepo:    repo.NewSpecRepo(),
		}
	})
	return svc
}
