package admin_menu_form_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminMenuFormService
	once sync.Once
)

type AdminMenuFormService struct {
	menu_formRepo repo.MenuFormRepo
}

func Get() *AdminMenuFormService {
	once.Do(func() {
		svc = &AdminMenuFormService{
			menu_formRepo: repo.NewMenuFormRepo(),
		}
	})
	return svc
}
