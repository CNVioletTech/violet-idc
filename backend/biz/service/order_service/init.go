package order_service

import (
	"sync"

	"Printf/backend_template/biz/model/repo"
)

var (
	svc  *OrderService
	once sync.Once
)

type OrderService struct {
	orderRepo       repo.OrderRepo
	orderItemRepo   repo.OrderItemRepo
	tenantRepo      repo.TenantRepo
	productRepo     repo.ProductRepo
	pricingPlanRepo repo.PricingPlanRepo
	couponRepo      repo.CouponRepo
	domainRepo      repo.ResourceDomainRepo
}

func Get() *OrderService {
	once.Do(func() {
		svc = &OrderService{
			orderRepo:       repo.NewOrderRepo(),
			orderItemRepo:   repo.NewOrderItemRepo(),
			tenantRepo:      repo.NewTenantRepo(),
			productRepo:     repo.NewProductRepo(),
			pricingPlanRepo: repo.NewPricingPlanRepo(),
			couponRepo:      repo.NewCouponRepo(),
			domainRepo:      repo.NewResourceDomainRepo(),
		}
	})
	return svc
}
