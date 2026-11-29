package admin_message_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminMessageService
	once sync.Once
)

type AdminMessageService struct {
	messageRepo repo.MessageRepo
}

func Get() *AdminMessageService {
	once.Do(func() {
		svc = &AdminMessageService{
			messageRepo: repo.NewMessageRepo(),
		}
	})
	return svc
}
