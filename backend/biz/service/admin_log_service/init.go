package admin_log_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminLogService
	once sync.Once
)

type AdminLogService struct {
	logRepo repo.LogRepo
}

func Get() *AdminLogService {
	once.Do(func() {
		svc = &AdminLogService{
			logRepo: repo.NewLogRepo(),
		}
	})
	return svc
}
