package product_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *ProductService
	once sync.Once
)

type ProductService struct {
	productRepo repo.ProductRepo
}

func Get() *ProductService {
	once.Do(func() {
		svc = &ProductService{
			productRepo: repo.NewProductRepo(),
		}
	})
	return svc
}
