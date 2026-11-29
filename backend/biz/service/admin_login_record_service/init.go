package admin_login_record_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminLoginRecordService
	once sync.Once
)

type AdminLoginRecordService struct {
	login_recordRepo repo.LoginRecordRepo
}

func Get() *AdminLoginRecordService {
	once.Do(func() {
		svc = &AdminLoginRecordService{
			login_recordRepo: repo.NewLoginRecordRepo(),
		}
	})
	return svc
}
