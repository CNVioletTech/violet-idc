package coupon_service

import (
	"sync"

	"Printf/backend_template/biz/model/repo"
)

var (
	svc  *CouponService
	once sync.Once
)

type CouponService struct {
	couponRepo         repo.CouponRepo
	couponTemplateRepo repo.CouponTemplateRepo
}

func Get() *CouponService {
	once.Do(func() {
		svc = &CouponService{
			couponRepo:         repo.NewCouponRepo(),
			couponTemplateRepo: repo.NewCouponTemplateRepo(),
		}
	})
	return svc
}
