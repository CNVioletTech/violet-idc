package admin_role_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminRoleService
	once sync.Once
)

type AdminRoleService struct {
	roleRepo repo.RoleRepo
	menuRepo repo.MenuRepo
}

func Get() *AdminRoleService {
	once.Do(func() {
		svc = &AdminRoleService{
			roleRepo: repo.NewRoleRepo(),
			menuRepo: repo.NewMenuRepo(),
		}
	})
	return svc
}
