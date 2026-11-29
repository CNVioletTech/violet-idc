package admin_user_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminUserService
	once sync.Once
)

type AdminUserService struct {
	userRepo repo.UserRepo
}

func Get() *AdminUserService {
	once.Do(func() {
		svc = &AdminUserService{
			userRepo: repo.NewUserRepo(),
		}
	})
	return svc
}
