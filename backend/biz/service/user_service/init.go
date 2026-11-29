package user_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *UserService
	once sync.Once
)

type UserService struct {
	userRepo repo.UserRepo
}

func Get() *UserService {
	once.Do(func() {
		svc = &UserService{
			userRepo: repo.NewUserRepo(),
		}
	})
	return svc
}
