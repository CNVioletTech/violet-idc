package admin_menu_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminMenuService
	once sync.Once
)

type AdminMenuService struct {
	menuRepo repo.MenuRepo
}

func Get() *AdminMenuService {
	once.Do(func() {
		svc = &AdminMenuService{
			menuRepo: repo.NewMenuRepo(),
		}
	})
	return svc
}
